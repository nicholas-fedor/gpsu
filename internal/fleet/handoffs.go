// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fleet

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// HandoffError reports an iDRAC that hasn't taken its fans back. They may keep
// the last speed gpsu set. The fleet keeps handing them off.
type HandoffError struct {
	// Err is why the iDRAC didn't take the fans.
	Err error

	// Server is the server that uses the iDRAC, or the one gpsu ran there.
	Server string

	// Address is where gpsu reached the iDRAC.
	Address string

	// InUse reports that a server uses this iDRAC. It is false once gpsu has none
	// there. gpsu then has no login for this iDRAC after a restart.
	InUse bool
}

// handoff is an iDRAC that hasn't taken its fans back.
type handoff struct {
	// err is why it didn't at the last try.
	err error

	// server is the server as its stopped controller ran it.
	server *member

	// worker runs the retries. It is nil until they start.
	worker *worker
}

// change is a handoff that became due or was settled.
type change struct {
	// spec is the server as it ran when the handoff failed.
	spec *Spec

	// due is false for a handoff that was settled.
	due bool
}

// The waits between the retries.
const (
	// waitGrowth multiplies the wait after each retry that fails.
	waitGrowth = 2

	// longestWait is where the wait stops growing. A longer reading interval
	// doesn't grow.
	longestWait = time.Minute
)

var (
	// ErrNotDue reports a handoff that ended while gpsu was stopped. gpsu
	// controls the fans of that iDRAC again.
	ErrNotDue = errors.New("fleet: the handoff is no longer due")

	// errLeftOver is why gpsu hands a server's fans off right after it starts.
	errLeftOver = errors.New("fleet: the iDRAC had not taken its fans when gpsu last stopped")
)

// Error names the iDRAC and why the handoff failed.
//
// Returns:
//   - string: the text.
func (e *HandoffError) Error() string {
	return "fleet: the iDRAC at " + e.Address + " did not take its fans back: " + e.Err.Error()
}

// Unwrap returns why the iDRAC didn't take the fans.
//
// Returns:
//   - error: the failure.
func (e *HandoffError) Unwrap() error {
	return e.Err
}

// HandoffDue reports whether the iDRAC of a server in passive mode hasn't taken
// the fans back yet.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - bool: true while the fleet keeps handing them off. It is false for a
//     server in active mode and for one the fleet does not have.
func (f *Fleet) HandoffDue(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	found, ok := f.members[name]

	return ok && found.spec.Control.Passive && f.handoffs[found.spec.Session.Address] != nil
}

// Released returns every handoff that is still due. Call it once Run has
// returned. It waits for a server that joins or leaves while the fleet stops.
// Its controller then hands its fans back too.
//
// Returns:
//   - []*HandoffError: the handoffs by server and address.
func (f *Fleet) Released() []*HandoffError {
	f.changing.Lock()
	defer f.changing.Unlock()

	f.running.Wait()

	f.mu.Lock()
	defer f.mu.Unlock()

	failed := make([]*HandoffError, 0, len(f.handoffs))

	for _, due := range f.handoffs {
		failed = append(failed, f.failure(due))
	}

	slices.SortFunc(failed, func(a, b *HandoffError) int {
		return cmp.Or(cmp.Compare(a.Server, b.Server), cmp.Compare(a.Address, b.Address))
	})

	return failed
}

// ResumeHandoff keeps handing an iDRAC its fans until it takes them. It is for a
// handoff that was still due when gpsu last stopped. It logs in as the passive
// server that uses the iDRAC now. That server can have another name than the one
// whose handoff failed.
//
// Parameters:
//   - address: where gpsu reached the iDRAC.
//
// Returns:
//   - error: [ErrUnknown] when no server uses the iDRAC, [ErrNotDue], or a
//     configuration the controller refuses.
func (f *Fleet) ResumeHandoff(address string) error {
	f.mu.Lock()

	f.used[address] = true

	user := f.user(address)

	f.mu.Unlock()

	if user == nil {
		return fmt.Errorf("%w at %s", ErrUnknown, address)
	}

	if !user.spec.Control.Passive {
		return fmt.Errorf("%w: %s", ErrNotDue, address)
	}

	// A passive server may log in with a lower privilege. The iDRAC takes a fan
	// command only from an administrator.
	spec := user.spec

	spec.Session.Privilege = ipmi.PrivilegeAdministrator

	left, err := f.connect(&spec)
	if err != nil {
		return err
	}

	f.owe(left, errLeftOver)

	return nil
}

// due returns the handoff an iDRAC still hasn't taken.
//
// Parameters:
//   - address: the iDRAC's address.
//
// Returns:
//   - error: a [*HandoffError]. It is nil for an iDRAC that took its fans back
//     and for one whose fans gpsu controls again.
func (f *Fleet) due(address string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	found, ok := f.handoffs[address]
	if user := f.user(address); !ok || user != nil && !user.spec.Control.Passive {
		return nil
	}

	return f.failure(found)
}

// failure describes a handoff that is due. The caller holds the lock.
//
// Parameters:
//   - due: the handoff.
//
// Returns:
//   - *HandoffError: the handoff.
func (f *Fleet) failure(due *handoff) *HandoffError {
	spec := &due.server.spec

	user := f.user(spec.Session.Address)
	if user != nil {
		spec = &user.spec
	}

	return &HandoffError{
		Err: due.err, Server: spec.Control.Name, Address: spec.Session.Address, InUse: user != nil,
	}
}

// note queues a change for the observers. The caller holds the lock.
//
// Parameters:
//   - news: the change.
//
// Returns:
//   - bool: true when the caller must call tell once it has released the lock.
//     Otherwise a call that already tells them gets to this change too.
func (f *Fleet) note(news change) bool {
	address := news.spec.Session.Address

	f.changes[address] = append(f.changes[address], news)

	return len(f.changes[address]) == 1
}

// owe notes a handoff that is due and starts its retries. Its observers then
// hear of it. An iDRAC has one handoff at a time.
//
// Parameters:
//   - left: the server as its stopped controller ran it.
//   - reason: why the iDRAC didn't take the fans.
func (f *Fleet) owe(left *member, reason error) {
	address := left.spec.Session.Address

	f.mu.Lock()

	if f.handoffs[address] != nil {
		f.mu.Unlock()

		return
	}

	due := &handoff{err: reason, server: left, worker: nil}

	f.handoffs[address] = due

	if f.ctx != nil {
		due.worker = f.launch(f.ctx, left, func(ctx context.Context) { f.retry(ctx, due) })
	}

	tells := f.note(change{spec: &left.spec, due: true})

	f.mu.Unlock()

	if tells {
		f.tell(address)
	}
}

// releaser returns the controller that hands the fans off. A passive server that
// uses the iDRAC now has the current login. Its client also knows when the iDRAC
// last refused that login and waits. Its login must be able to send fan
// commands. The controller that stopped does it otherwise.
//
// Parameters:
//   - due: the handoff.
//
// Returns:
//   - *control.Controller: the controller.
func (f *Fleet) releaser(due *handoff) *control.Controller {
	f.mu.Lock()
	defer f.mu.Unlock()

	user := f.user(due.server.spec.Session.Address)
	if user != nil && user.spec.Control.Passive && user.spec.Session.Privilege == ipmi.PrivilegeAdministrator {
		return user.controller
	}

	return due.server.controller
}

// retry hands the fans off until the iDRAC takes them. It first waits for one
// reading interval. Each later wait is twice as long, up to a minute.
//
// Parameters:
//   - ctx: ends the retries.
//   - due: the handoff.
func (f *Fleet) retry(ctx context.Context, due *handoff) {
	spec := &due.server.spec
	wait := spec.Control.Interval
	longest := max(wait, longestWait)

	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}

		err := f.releaser(due).Release(ctx)
		if err == nil {
			break
		}

		// gpsu is stopping, or it controls these fans again.
		if ctx.Err() != nil {
			return
		}

		f.mu.Lock()

		due.err = err

		f.mu.Unlock()

		wait = min(waitGrowth*wait, longest)
	}

	f.mu.Lock()

	f.used[spec.Session.Address] = false

	f.mu.Unlock()

	if f.settle(due) {
		f.cfg.Log.Info(ctx, "Fan control handed back after a failed handoff", keyServer, spec.Control.Name,
			keyBMC, spec.Session.Address)
	}
}

// settle ends a handoff. The observers then hear of it.
//
// Parameters:
//   - due: the handoff.
//
// Returns:
//   - bool: false for a handoff that had already ended.
func (f *Fleet) settle(due *handoff) bool {
	spec := &due.server.spec
	address := spec.Session.Address

	f.mu.Lock()

	if f.handoffs[address] != due {
		f.mu.Unlock()

		return false
	}

	delete(f.handoffs, address)

	tells := f.note(change{spec: spec, due: false})

	f.mu.Unlock()

	if tells {
		f.tell(address)
	}

	return true
}

// takeOver ends the retries for an iDRAC whose fans gpsu controls again. They
// have stopped once it returns. They therefore never undo the new
// controller's first command.
//
// Parameters:
//   - address: the iDRAC's address.
func (f *Fleet) takeOver(address string) {
	f.mu.Lock()

	due := f.handoffs[address]

	f.mu.Unlock()

	if due != nil && f.settle(due) {
		due.worker.stop()
	}
}

// tell tells the observers how an iDRAC's handoffs changed, in order. It goes on
// until they have heard every change, including those that come meanwhile.
//
// Parameters:
//   - address: the iDRAC's address.
func (f *Fleet) tell(address string) {
	for told := 0; ; told++ {
		f.mu.Lock()

		if told == len(f.changes[address]) {
			delete(f.changes, address)
			f.mu.Unlock()

			return
		}

		news := f.changes[address][told]

		f.mu.Unlock()

		for _, observer := range f.cfg.Observers {
			if news.due {
				observer.HandoffDue(news.spec)
			} else {
				observer.HandoffSettled(news.spec)
			}
		}
	}
}

// user returns the server that uses an iDRAC now. Several can. One in active mode
// comes first, because gpsu then controls the fans. The passive one whose login
// has the highest privilege comes next. The caller holds the lock.
//
// Parameters:
//   - address: the iDRAC's address.
//
// Returns:
//   - *member: the server, or nil for none.
func (f *Fleet) user(address string) *member {
	var user *member

	for _, name := range slices.Sorted(maps.Keys(f.members)) {
		found := f.members[name]

		switch {
		case found.spec.Session.Address != address:
		case !found.spec.Control.Passive:
			return found
		case user == nil, found.spec.Session.Privilege > user.spec.Session.Privilege:
			user = found
		default:
		}
	}

	return user
}
