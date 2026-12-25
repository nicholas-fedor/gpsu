// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fleet

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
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

	// Users are the servers that use the iDRAC now in name order.
	Users []string
}

// handoff is an iDRAC that hasn't taken its fans back. It lasts until the iDRAC
// takes them or a controller in active mode commands them.
type handoff struct {
	// err is why the iDRAC didn't take them at the last try.
	err error

	// server is the server that hands the fans off when the one that uses the iDRAC
	// now can't. While the retries run, its controller has stopped or runs in
	// passive mode.
	server *member

	// worker runs the retries. It is nil while they don't run.
	worker *worker
}

// settler settles the handoff at an iDRAC once a controller's command reaches it.
// It passes each sample on.
type settler struct {
	// fleet holds the handoff.
	fleet *Fleet

	// address is the iDRAC's address.
	address string
}

// The waits between the retries.
const (
	// waitGrowth multiplies the wait after each retry that fails.
	waitGrowth = 2

	// longestWait is where the wait stops growing. A longer reading interval
	// doesn't grow.
	longestWait = time.Minute
)

var _ control.Recorder = settler{}

// errLeftOver is why gpsu hands a server's fans off right after it starts.
var errLeftOver = errors.New("fleet: the iDRAC had not taken its fans when gpsu last stopped")

// Error names the iDRAC and why the handoff failed.
//
// Returns:
//   - string: the text.
func (e *HandoffError) Error() string {
	return "fleet: the iDRAC at " + e.Address + " did not take its fans back: " + e.Err.Error()
}

// InUse reports whether a server uses the iDRAC now. Without one, gpsu has no login
// for the iDRAC after a restart. The handoff then ends when gpsu stops.
//
// Returns:
//   - bool: false after the last server there was removed or got another address.
func (e *HandoffError) InUse() bool {
	return len(e.Users) > 0
}

// Unwrap returns why the iDRAC didn't take the fans.
//
// Returns:
//   - error: the failure.
func (e *HandoffError) Unwrap() error {
	return e.Err
}

// Record settles the handoff once the iDRAC took a command. In passive mode none
// is sent.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample.
func (s settler) Record(server string, sample *control.Sample) {
	if sample.Sent {
		s.fleet.settle(s.address)
	}

	s.fleet.cfg.Recorder.Record(server, sample)
}

// HandoffDue reports whether the iDRAC of a server in passive mode hasn't taken
// the fans back yet.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - bool: true while the fleet keeps handing them off. It is false while a
//     server in active mode uses the iDRAC and for a server the fleet does not
//     have.
func (f *Fleet) HandoffDue(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	found, ok := f.members[name]

	return ok && f.owed(found.spec.Session.Address) != nil
}

// Handoffs returns every handoff that is due now.
//
// Returns:
//   - []*HandoffError: the handoffs by server and address.
func (f *Fleet) Handoffs() []*HandoffError {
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

	return f.Handoffs()
}

// ResumeHandoff keeps handing an iDRAC its fans until it takes them. It is for a
// handoff that was still due when gpsu last stopped. It logs in as the server that
// uses the iDRAC now. That server can have another name than the one whose handoff
// failed. The iDRAC refuses the handoff when that login can't send fan commands.
// One in active mode keeps the handoff waiting until it commands the fans.
//
// Parameters:
//   - address: where gpsu reached the iDRAC.
//
// Returns:
//   - error: [ErrUnknown] when no server uses the iDRAC.
func (f *Fleet) ResumeHandoff(address string) error {
	f.mu.Lock()

	f.used[address] = true

	user := f.user(address)

	f.mu.Unlock()

	if user == nil {
		return fmt.Errorf("%w at %s", ErrUnknown, address)
	}

	f.owe(user, errLeftOver)

	return nil
}

// changed tells the observers that the handoff at an iDRAC changed.
//
// Parameters:
//   - address: the iDRAC's address.
func (f *Fleet) changed(address string) {
	f.mu.Lock()

	servers := f.users(address)

	f.mu.Unlock()

	for _, observer := range f.cfg.Observers {
		observer.HandoffChanged(servers)
	}
}

// due returns the handoff an iDRAC still hasn't taken.
//
// Parameters:
//   - address: the iDRAC's address.
//
// Returns:
//   - error: a [*HandoffError]. It is nil for an iDRAC that took its fans back
//     and for one that a server in active mode uses.
func (f *Fleet) due(address string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	found := f.owed(address)
	if found == nil {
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
	address := due.server.spec.Session.Address

	return &HandoffError{
		Err: due.err, Server: cmp.Or(f.user(address), due.server).spec.Control.Name, Address: address,
		Users: f.users(address),
	}
}

// owe notes a handoff that is due and starts its retries. The observers then hear
// of it. An iDRAC has one handoff at a time. One whose retries already run stays as
// it is. One that paused goes on. It keeps its earlier server when only that one's
// login is known to work for fan commands.
//
// Parameters:
//   - left: the server that hands the fans off.
//   - reason: why the iDRAC didn't take the fans.
func (f *Fleet) owe(left *member, reason error) {
	address := left.spec.Session.Address

	f.mu.Lock()

	known, ok := f.handoffs[address]
	if ok && known.worker != nil {
		f.mu.Unlock()

		return
	}

	if ok && known.server.proven() && !left.proven() {
		left = known.server
	}

	due := &handoff{err: reason, server: left, worker: nil}

	f.handoffs[address] = due

	f.pursue(due)
	f.mu.Unlock()
	f.changed(address)
}

// owed returns the handoff that the fleet retries at an iDRAC. The caller holds the
// lock.
//
// Parameters:
//   - address: the iDRAC's address.
//
// Returns:
//   - *handoff: the handoff. It is nil for none and while a server in active mode
//     uses the iDRAC. A retry would take the fans from that server.
func (f *Fleet) owed(address string) *handoff {
	due, ok := f.handoffs[address]
	if !ok {
		return nil
	}

	if user := f.user(address); user != nil && !user.spec.Control.Passive {
		return nil
	}

	return due
}

// pursue starts the retries of a handoff once the fleet runs. They wait while a
// server in active mode uses the iDRAC. The caller holds the lock.
//
// Parameters:
//   - due: the handoff.
func (f *Fleet) pursue(due *handoff) {
	if f.ctx == nil || f.owed(due.server.spec.Session.Address) == nil {
		return
	}

	spec := &due.server.spec

	due.worker = f.launch(f.ctx, due.server, func(ctx context.Context) { f.retry(ctx, due, spec) })
}

// release hands the fans off once. The passive server that uses the iDRAC now has the
// current login. Its client also knows when the iDRAC last refused that login and
// waits. It comes first when that login can send fan commands. The handoff's own
// server comes next. Its login still works when the current one is mistyped.
//
// Parameters:
//   - ctx: cancellation.
//   - due: the handoff.
//
// Returns:
//   - error: why the first of them failed, or nil once the iDRAC took the fans.
func (f *Fleet) release(ctx context.Context, due *handoff) error {
	f.mu.Lock()

	controllers := []*control.Controller{due.server.controller}
	user := f.user(due.server.spec.Session.Address)
	other := user != nil && user != due.server && user.spec.Control.Passive

	if other && user.administers() {
		controllers = slices.Insert(controllers, 0, user.controller)
	}

	f.mu.Unlock()

	var failed error

	for _, controller := range controllers {
		err := controller.Release(ctx)
		if err == nil {
			return nil
		}

		if failed == nil {
			failed = err
		}
	}

	return failed
}

// retain keeps the login of a server in passive mode that leaves while a handoff is
// due at its iDRAC. The handoff then uses it when it is known to work for fan
// commands. Otherwise the handoff keeps the login it had.
//
// Parameters:
//   - left: the server. Its controller has stopped.
func (f *Fleet) retain(left *member) {
	f.mu.Lock()
	defer f.mu.Unlock()

	due, ok := f.handoffs[left.spec.Session.Address]
	if ok && left.proven() {
		due.server = left
	}
}

// retry hands the fans off until the iDRAC takes them. It first waits for one
// reading interval. Each later wait is twice as long, up to a minute.
//
// Parameters:
//   - ctx: ends the retries.
//   - due: the handoff.
//   - spec: the server whose handoff failed.
func (f *Fleet) retry(ctx context.Context, due *handoff, spec *Spec) {
	wait := spec.Control.Interval
	longest := max(wait, longestWait)

	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}

		err := f.release(ctx, due)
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

	f.settle(spec.Session.Address)
	f.cfg.Log.Info(ctx, "Fan control handed back after a failed handoff", keyServer, spec.Control.Name,
		keyBMC, spec.Session.Address)
}

// settle notes that the iDRAC took the fans or that a controller's command reached
// it. A handoff that was due there has ended. The observers then hear of it.
//
// Parameters:
//   - address: the iDRAC's address.
func (f *Fleet) settle(address string) {
	f.mu.Lock()

	_, due := f.handoffs[address]

	delete(f.handoffs, address)

	// Whether gpsu set the fans now depends only on what the current controllers
	// send.
	f.used[address] = false

	f.mu.Unlock()

	if due {
		f.changed(address)
	}
}

// suspend stops the retries at an iDRAC. They have ended once it returns. They
// therefore never undo the first command of a controller that starts then. The
// handoff stays due until that command reaches the iDRAC.
//
// Parameters:
//   - address: the iDRAC's address.
func (f *Fleet) suspend(address string) {
	var retries *worker

	f.mu.Lock()

	due, ok := f.handoffs[address]
	if ok {
		retries, due.worker = due.worker, nil
	}

	f.mu.Unlock()

	if ok {
		retries.stop()
		f.changed(address)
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

	for _, name := range f.users(address) {
		found := f.members[name]

		switch {
		case !found.spec.Control.Passive:
			return found
		case user == nil, found.spec.Session.Privilege > user.spec.Session.Privilege:
			user = found
		default:
		}
	}

	return user
}

// users returns the servers that use an iDRAC now. The caller holds the lock.
//
// Parameters:
//   - address: the iDRAC's address.
//
// Returns:
//   - []string: their names in order.
func (f *Fleet) users(address string) []string {
	var names []string

	for name, found := range f.members {
		if found.spec.Session.Address == address {
			names = append(names, name)
		}
	}

	slices.Sort(names)

	return names
}
