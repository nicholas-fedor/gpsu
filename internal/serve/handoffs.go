// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// handoffBook keeps the handoffs that are due in the store. gpsu then resumes
// them after a restart.
type handoffBook struct {
	// store keeps the handoffs.
	store *store.Store

	// log records the handoffs resumed and what fails.
	log control.Logger

	// servers hand the fans off.
	servers *roster

	// changed asks run for another write.
	changed chan struct{}

	// waiting are the stored handoffs at an iDRAC that no running server uses.
	waiting []store.Handoff

	// mu guards waiting.
	mu sync.Mutex
}

// keyBMC is the log key of an iDRAC's address.
const keyBMC = "bmc"

// Writing the handoffs.
const (
	// handoffWriteTimeout bounds one write. gpsu may be stopping then.
	handoffWriteTimeout = 5 * time.Second

	// handoffWriteRetry is the wait after a write that failed.
	handoffWriteRetry = 30 * time.Second
)

// newHandoffBook returns a book with no handoff that waits.
//
// Parameters:
//   - stored: keeps the handoffs.
//   - log: records the handoffs resumed and what fails.
//   - servers: hand the fans off.
//
// Returns:
//   - *handoffBook: the book.
func newHandoffBook(stored *store.Store, log control.Logger, servers *roster) *handoffBook {
	return &handoffBook{
		store: stored, log: log, servers: servers, changed: make(chan struct{}, 1), waiting: nil, mu: sync.Mutex{},
	}
}

// due returns the handoffs to store. Those are the ones the fleet keeps trying and
// the ones that wait.
//
// Returns:
//   - []store.Handoff: one handoff for each iDRAC.
func (b *handoffBook) due() []store.Handoff {
	due := map[string]store.Handoff{}

	b.mu.Lock()

	for _, handoff := range b.waiting {
		due[handoff.Address] = handoff
	}

	b.mu.Unlock()

	// A handoff stops waiting only once the fleet has it. Asking the fleet second
	// therefore never misses one that resumes meanwhile.
	for _, handoff := range b.servers.fleet.Handoffs() {
		due[handoff.Address] = store.Handoff{
			Address: handoff.Address, Server: handoff.Origin, GUID: handoff.GUID,
		}
	}

	return slices.Collect(maps.Values(due))
}

// load reads the handoffs that were due when gpsu last stopped. They then wait
// for resume.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: a failed query.
func (b *handoffBook) load(ctx context.Context) error {
	due, err := b.store.Handoffs(ctx)
	if err != nil {
		return err //nolint:wrapcheck // The store's error names the store.
	}

	b.waiting = due

	return nil
}

// resume resumes the handoffs that wait with the login of the server that uses each
// iDRAC now. One at an iDRAC that no server uses waits while a stored server is
// stopped. That server may use the iDRAC. Otherwise a warning names the iDRAC, and
// gpsu forgets the handoff. It is for the start and for each server that joins
// later. Calls must not overlap.
//
// Parameters:
//   - ctx: cancellation.
func (b *handoffBook) resume(ctx context.Context) {
	if len(b.waiting) == 0 {
		return
	}

	var waiting []store.Handoff

	for _, handoff := range b.waiting {
		err := b.servers.fleet.ResumeHandoff(handoff.Server, handoff.Address, handoff.GUID)

		switch {
		case err == nil:
			b.log.Info(ctx, "Picked up a handoff that was still due", keyServer, handoff.Server,
				keyBMC, handoff.Address)
		case b.stopped(ctx):
			waiting = append(waiting, handoff)
			b.log.Warn(ctx, "A handoff that was still due didn't resume", keyServer, handoff.Server,
				keyBMC, handoff.Address, keyError, err)
		default:
			// Nothing else says so after a crash. gpsu then sent no notification.
			b.log.Warn(ctx, "Fans may be stuck at an iDRAC that no server uses. Run gpsu handoff against it",
				keyServer, handoff.Server, keyBMC, handoff.Address)
		}
	}

	b.mu.Lock()

	b.waiting = waiting

	b.mu.Unlock()
	b.wake()
}

// run writes the handoffs now and after each change until ctx ends. It tries again
// after a write that failed.
//
// Parameters:
//   - ctx: ends the writes.
func (b *handoffBook) run(ctx context.Context) {
	for {
		var again <-chan time.Time

		if !b.write(ctx) {
			again = time.After(handoffWriteRetry)
		}

		select {
		case <-ctx.Done():
			return
		case <-b.changed:
		case <-again:
		}
	}
}

// start resumes the stored handoffs. It then keeps the store current in the
// background. It forgets each handoff at an iDRAC that no server uses. Every step
// that can still keep the controllers from running therefore comes first. It goes on
// when ctx ends, because a handoff can still fail while the controllers stop.
//
// Parameters:
//   - ctx: carries values.
//
// Returns:
//   - func(): writes the handoffs a last time and stops. A warning then names each
//     iDRAC that hasn't taken its fans back. Call it once every controller has
//     stopped. It takes at most 5 seconds.
func (b *handoffBook) start(ctx context.Context) func() {
	ctx = context.WithoutCancel(ctx)

	b.resume(ctx)

	var running sync.WaitGroup

	runCtx, cancel := context.WithCancel(ctx)

	running.Go(func() { b.run(runCtx) })

	return func() {
		cancel()
		running.Wait()
		b.write(ctx)

		for _, handoff := range b.due() {
			b.log.Warn(ctx, "gpsu stopped before an iDRAC took its fans back", keyServer, handoff.Server,
				keyBMC, handoff.Address)
		}
	}
}

// stopped reports whether any stored server doesn't run. It can still join at an
// iDRAC that no server uses now.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - bool: false once every stored server runs. True when the store didn't
//     answer.
func (b *handoffBook) stopped(ctx context.Context) bool {
	stored, err := b.store.Servers(ctx)

	return err != nil || slices.ContainsFunc(stored, func(server store.Server) bool {
		_, runs := b.servers.fleet.Spec(server.Name)

		return !runs
	})
}

// wake asks for the handoffs to be written again. It doesn't wait for the store.
func (b *handoffBook) wake() {
	select {
	case b.changed <- struct{}{}:
	default:
	}
}

// write stores which handoffs are due now. It takes at most 5 seconds.
//
// Parameters:
//   - ctx: ends the write.
//
// Returns:
//   - bool: false when the write failed.
func (b *handoffBook) write(ctx context.Context) bool {
	limited, cancel := context.WithTimeout(ctx, handoffWriteTimeout)
	defer cancel()

	err := b.store.SaveHandoffs(limited, b.due())

	// One that ctx ended isn't a failure of the store.
	if err != nil && ctx.Err() == nil {
		b.log.Warn(ctx, "Storing which handoffs are due failed", keyError, err)
	}

	return err == nil
}
