// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/fleet"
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

	// waiting are the stored handoffs at an iDRAC that no running server uses.
	waiting []store.Handoff
}

// keyBMC is the log key of an iDRAC's address.
const keyBMC = "bmc"

// handoffSaveTimeout bounds storing a handoff. gpsu may be stopping then.
const handoffSaveTimeout = 5 * time.Second

// clear forgets a handoff that is no longer due.
//
// Parameters:
//   - ctx: carries values. Its end doesn't stop the statement.
//   - address: the iDRAC's address.
func (b *handoffBook) clear(ctx context.Context, address string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handoffSaveTimeout)
	defer cancel()

	err := b.store.ClearHandoff(ctx, address)
	if err != nil {
		b.log.Warn(ctx, "Forgetting a handoff failed", keyBMC, address, keyError, err)
	}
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

// resume hands off the handoffs that wait with the login of the server that uses
// each iDRAC now. It forgets those that are no longer due. One at an iDRAC that no
// server uses waits while a stored server is stopped. That server may use the
// iDRAC. A warning then names the iDRAC before gpsu forgets it. Call it once the
// stored servers have joined and again after each later join. Calls must not
// overlap.
//
// Parameters:
//   - ctx: cancellation.
func (b *handoffBook) resume(ctx context.Context) {
	waiting := b.waiting

	b.waiting = nil

	for _, handoff := range waiting {
		err := b.servers.fleet.ResumeHandoff(handoff.Address)

		switch {
		case err == nil:
			b.log.Info(ctx, "Resuming a handoff that was still due", keyServer, handoff.Server,
				keyBMC, handoff.Address)
		case errors.Is(err, fleet.ErrNotDue):
			b.clear(ctx, handoff.Address)
		case errors.Is(err, fleet.ErrUnknown) && !b.stopped(ctx):
			// Nothing else says so after a crash. gpsu then sent no notification.
			b.log.Warn(ctx, "Fans may be stuck at an iDRAC that no server uses. Run gpsu handoff against it",
				keyServer, handoff.Server, keyBMC, handoff.Address)
			b.clear(ctx, handoff.Address)
		default:
			b.waiting = append(b.waiting, handoff)
			b.log.Warn(ctx, "A handoff that was still due didn't resume", keyServer, handoff.Server,
				keyBMC, handoff.Address, keyError, err)
		}
	}
}

// save keeps a handoff that is due.
//
// Parameters:
//   - ctx: carries values. Its end doesn't stop the statement.
//   - spec: the server as it ran.
func (b *handoffBook) save(ctx context.Context, spec *fleet.Spec) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handoffSaveTimeout)
	defer cancel()

	err := b.store.SaveHandoff(ctx, store.Handoff{Address: spec.Session.Address, Server: spec.Control.Name})
	if err != nil {
		b.log.Warn(ctx, "Keeping a handoff that is due failed", keyServer, spec.Control.Name, keyBMC,
			spec.Session.Address, keyError, err)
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
