// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fleet

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"iter"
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

	// Origin is the server gpsu ran when it last set the fans. Another one can use the
	// address since.
	Origin string

	// Address is where gpsu reached the iDRAC.
	Address string

	// Users are the servers that use the iDRAC now in name order.
	Users []string

	// GUID is the iDRAC's managed system GUID. It is zeros when gpsu doesn't know it.
	GUID ipmi.GUID
}

// handoff is an iDRAC that hasn't taken its fans back. It lasts until the iDRAC
// takes them, a controller in active mode commands them, or another iDRAC answers at
// the address.
type handoff struct {
	// err is why the iDRAC didn't take them at the last try.
	err error

	// server is the server that hands the fans off when the one that uses the iDRAC
	// now can't. While the retries run, its controller has stopped or runs in
	// passive mode.
	server *member

	// worker runs the retries. It is nil while they don't run.
	worker *worker

	// origin is the name of the server gpsu ran when it last set the fans. It stays the
	// same once the fleet has the handoff.
	origin string

	// guid is the iDRAC's GUID. It is zeros when gpsu doesn't know it. It stays the same
	// once the fleet has the handoff.
	guid ipmi.GUID
}

// speeds maps an iDRAC's address to the handoff of a speed left there by an earlier run or
// a stopped controller. A speed that a running controller sent isn't here.
// [control.Controller.SentSpeed] reports that one. An address is in one of three states:
//
//   - It is missing when no speed is left there, or once a controller's command has
//     reached the iDRAC since.
//   - Its handoff is nil when an earlier run may have left a speed.
//   - Its handoff is set once the iDRAC didn't take its fans back.
type speeds map[string]*handoff

// settler settles the handoff at an iDRAC once a controller's command reaches it.
// It passes each sample on.
type settler struct {
	// fleet holds the handoff.
	fleet *Fleet

	// server is the controller's server.
	server *member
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

// Record settles the handoff once the iDRAC took a command. The handoff is lost once
// another iDRAC answered one, even with a rejection. In passive mode none is sent. It
// also tells the observers when the controller lost an iDRAC that still had its speed.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample.
func (s settler) Record(server string, sample *control.Sample) {
	s.fleet.checkSpeed(s.server)

	// A retry can use the controller of a server in passive mode at this moment.
	if sample.Sent || sample.SendErr != nil {
		address, guid := s.server.spec.Session.Address, s.server.controller.Commanded()
		due := s.fleet.handoffAt(address)

		if sample.Sent {
			s.fleet.moved(address, guid)
		}

		if sample.Sent || due != nil && due.guid.Differs(guid) {
			s.fleet.settle(address, due, guid)
		}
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

	failed := make([]*HandoffError, 0, len(f.speeds))

	for _, due := range f.speeds.due() {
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
//   - origin: the server gpsu ran when it last set the fans.
//   - address: where gpsu reached the iDRAC.
//   - guid: the iDRAC's GUID, or zeros when it isn't known.
//
// Returns:
//   - error: [ErrUnknown] when no server uses the iDRAC.
func (f *Fleet) ResumeHandoff(origin, address string, guid ipmi.GUID) error {
	f.mu.Lock()

	f.speeds.suspect(address)

	user := f.user(address)

	f.mu.Unlock()

	if user == nil {
		return fmt.Errorf("%w at %s", ErrUnknown, address)
	}

	f.owe(&handoff{err: errLeftOver, server: user, worker: nil, origin: origin, guid: guid})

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

// checkSpeed tells the observers when a controller lost an iDRAC that still had its
// speed. A handoff that was due at that iDRAC is lost with it. The observers therefore
// hear of one lost iDRAC once.
//
// Parameters:
//   - server: the controller's server.
func (f *Fleet) checkSpeed(server *member) {
	guid, lost := server.controller.SpeedLost()
	if !lost {
		return
	}

	address := server.spec.Session.Address

	f.mu.Lock()

	due := f.speeds[address]

	// The iDRAC whose fans gpsu may have set is gone. A handoff that is due at another one
	// goes on.
	gone := due == nil || !due.guid.Differs(guid)
	if gone {
		delete(f.speeds, address)
	}

	f.mu.Unlock()

	f.lose(server.spec.Control.Name, address)

	if gone && due != nil {
		f.changed(address)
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
		Users: f.users(address), Origin: due.origin, GUID: due.guid,
	}
}

// handoffAt returns the handoff that is due at an iDRAC.
//
// Parameters:
//   - address: the iDRAC's address.
//
// Returns:
//   - *handoff: the handoff, or nil for none.
func (f *Fleet) handoffAt(address string) *handoff {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.speeds[address]
}

// logins returns the servers whose logins a retry uses. The passive server that uses the
// iDRAC now has the current login. Its client also knows when the iDRAC last refused
// that login and waits. It comes first when that login can send fan commands. The
// handoff's own server comes next. Its login still works when the current one is
// mistyped.
//
// Parameters:
//   - due: the handoff.
//
// Returns:
//   - servers: the ones that hand the fans off in order.
//   - reader: the passive one whose login can't send fan commands, or nil for none. It
//     only shows whether another iDRAC answers.
//
//nolint:nonamedreturns // Two results of one kind need names.
func (f *Fleet) logins(due *handoff) (servers []*member, reader *member) {
	f.mu.Lock()
	defer f.mu.Unlock()

	user := f.user(due.server.spec.Session.Address)

	switch {
	case user == nil, user == due.server, !user.spec.Control.Passive:
		return []*member{due.server}, nil
	case user.administers():
		return []*member{user, due.server}, nil
	default:
		return []*member{due.server}, user
	}
}

// lose tells the observers that another iDRAC took over the address of one that hadn't
// taken its fans back.
//
// Parameters:
//   - server: the server gpsu ran at the earlier iDRAC.
//   - address: where gpsu reached it.
func (f *Fleet) lose(server, address string) {
	for _, observer := range f.cfg.Observers {
		observer.HandoffLost(server, address)
	}
}

// moved ends the handoffs that are due at an earlier address of an iDRAC once it took
// a fan command at its present one. The observers then hear of them. Never call it for
// an iDRAC that only answered. Its fans may still have the last speed gpsu set.
//
// Parameters:
//   - address: the iDRAC's present address.
//   - guid: the iDRAC's GUID, or zeros when it isn't known.
func (f *Fleet) moved(address string, guid ipmi.GUID) {
	var ended []string

	f.mu.Lock()

	for earlier, due := range f.speeds.due() {
		if earlier == address || !due.guid.Same(guid) {
			continue
		}

		if due.worker != nil {
			due.worker.cancel()
		}

		delete(f.speeds, earlier)

		ended = append(ended, earlier)
	}

	f.mu.Unlock()

	for _, earlier := range ended {
		f.changed(earlier)
	}
}

// owe notes a handoff that is due and starts its retries. The observers then hear
// of it. An iDRAC has one handoff at a time. One whose retries already run stays as
// it is. One that paused goes on. It keeps its earlier server when only that one's
// login is known to work for fan commands. One that waits for another iDRAC is lost.
//
// Parameters:
//   - due: the handoff. Its retries don't run yet.
func (f *Fleet) owe(due *handoff) {
	address := due.server.spec.Session.Address

	f.mu.Lock()

	known := f.speeds[address]
	if known != nil && known.worker != nil {
		f.mu.Unlock()

		return
	}

	replaced := known != nil && known.guid.Differs(due.guid)

	if known != nil && !replaced {
		// Only a speed that reached the same iDRAC makes its server the one that last set
		// the fans.
		if !known.guid.Same(due.guid) {
			due.origin = known.origin
		}

		due.guid = due.guid.Or(known.guid)

		if known.server.proven() && !due.server.proven() {
			due.server = known.server
		}
	}

	f.speeds[address] = due

	f.pursue(due)
	f.mu.Unlock()

	if replaced {
		f.lose(known.origin, address)
	}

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
	due := f.speeds[address]
	if due == nil {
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

// release hands the fans off once. Another iDRAC that answers at the address may get the
// command too. That is harmless, because it leaves the fans to that iDRAC. The handoffs
// at earlier addresses of an iDRAC that took the command end too.
//
// Parameters:
//   - ctx: cancellation.
//   - due: the handoff.
//
// Returns:
//   - ipmi.GUID: the GUID of the iDRAC that answered.
//   - error: why the first login failed. It is nil once the iDRAC took the fans or
//     another one answered.
func (f *Fleet) release(ctx context.Context, due *handoff) (ipmi.GUID, error) {
	servers, reader := f.logins(due)

	if reader != nil {
		guid := reader.identify(ctx)
		if due.guid.Differs(guid) {
			return guid, nil
		}
	}

	var failed error

	for _, server := range servers {
		err := server.controller.Release(ctx)

		guid := server.controller.Commanded()
		if err == nil {
			f.moved(server.spec.Session.Address, guid)

			return guid, nil
		}

		if due.guid.Differs(guid) {
			return guid, nil
		}

		if failed == nil {
			failed = err
		}
	}

	return ipmi.GUID{}, failed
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

	due := f.speeds[left.spec.Session.Address]
	if due != nil && left.proven() {
		due.server = left
	}
}

// retry hands the fans off until the iDRAC takes them or another one answers. It first
// waits for one reading interval. Each later wait is twice as long, up to a minute.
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

		guid, err := f.release(ctx, due)
		if err == nil {
			if f.settle(spec.Session.Address, due, guid) {
				f.cfg.Log.Info(ctx, "Fan control handed back after a failed handoff", keyServer, spec.Control.Name,
					keyBMC, spec.Session.Address)
			}

			return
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
}

// settle notes that the iDRAC took the fans, or that a controller's command reached
// it. It also notes that another iDRAC answered at the address. A handoff that was due
// there has ended. The observers then hear of it. It is lost when it was due at another
// iDRAC. A newer handoff at the address goes on, because gpsu set those fans since.
//
// Parameters:
//   - address: the iDRAC's address.
//   - due: the handoff that was due there, or nil for none.
//   - guid: the GUID of the iDRAC that answered, or zeros when it isn't known.
//
// Returns:
//   - bool: true when the handoff was due at that iDRAC and has ended now.
func (f *Fleet) settle(address string, due *handoff, guid ipmi.GUID) bool {
	f.mu.Lock()

	if f.speeds[address] != due {
		f.mu.Unlock()

		return false
	}

	// Whether gpsu set the fans now depends only on what the current controllers
	// send.
	delete(f.speeds, address)

	f.mu.Unlock()

	if due == nil {
		return false
	}

	replaced := due.guid.Differs(guid)
	if replaced {
		f.lose(due.origin, address)
	}

	f.changed(address)

	return !replaced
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

	due := f.speeds[address]
	if due != nil {
		retries, due.worker = due.worker, nil
	}

	f.mu.Unlock()

	if due != nil {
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

// due returns the handoffs that are due.
//
// Returns:
//   - [iter.Seq2]: each iDRAC's address and its handoff. The loop may
//     delete the iDRAC it is at.
func (s speeds) due() iter.Seq2[string, *handoff] {
	return func(yield func(string, *handoff) bool) {
		for address, due := range s {
			if due != nil && !yield(address, due) {
				return
			}
		}
	}
}

// suspect notes that an earlier run may have left a speed at an iDRAC. A handoff that is due there stays.
//
// Parameters:
//   - address: the iDRAC's address.
func (s speeds) suspect(address string) {
	if _, ok := s[address]; !ok {
		s[address] = nil
	}
}
