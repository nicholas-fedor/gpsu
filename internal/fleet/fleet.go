// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fleet

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/dell"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
)

// Spec describes one server the fleet runs.
type Spec struct {
	// Session is how to log in to the server's BMC.
	Session lanplus.Config

	// Control is the server's controller configuration. Its name names the
	// server.
	Control control.Config
}

// Observer hears of servers joining and leaving the fleet. An observer may look
// servers up. It never adds, replaces, or removes one, because the fleet makes one
// change at a time and waits for its observers.
type Observer interface {
	// Joined hears of a server that joined. Its controller has not ticked
	// yet.
	//
	// Parameters:
	//   - spec: the server.
	Joined(spec *Spec)

	// Left hears of a server that left. Its controller has stopped.
	//
	// Parameters:
	//   - name: the server's name.
	Left(name string)

	// HandoffChanged hears that an iDRAC's handoff became due, paused, went on, or
	// settled. Two calls can overlap or change places. An observer therefore reads
	// what is due now with [Fleet.Handoffs] or [Fleet.HandoffDue].
	//
	// Parameters:
	//   - servers: the servers that use the iDRAC now in name order.
	HandoffChanged(servers []string)

	// HandoffLost hears that another iDRAC took over the address of one that hadn't
	// taken its fans back. gpsu can't reach the earlier one. Its fans may keep the
	// last speed gpsu set.
	//
	// Parameters:
	//   - server: the server gpsu ran at the earlier iDRAC.
	//   - address: where gpsu reached it.
	HandoffLost(server, address string)
}

// Config is what a [Fleet] needs.
type Config struct {
	// Connect returns the session for a server's BMC.
	Connect func(spec *Spec) control.Session

	// Log records what the controllers do.
	Log control.Logger

	// Recorder receives every controller's samples.
	Recorder control.Recorder

	// Panicked hears of a panic in a controller. The fleet then stops every
	// controller.
	Panicked func(err error)

	// Observers hear of servers joining and leaving and of handoffs.
	Observers []Observer
}

// Fleet runs a controller for each server.
type Fleet struct {
	// ctx ends the controllers. It is nil until Run.
	ctx context.Context //nolint:containedctx // Controllers that join later run under Run's context.

	// cancel stops every controller. It is nil until Run.
	cancel context.CancelFunc

	// members are the servers by name.
	members map[string]*member

	// handoffs are the iDRACs that haven't taken their fans back by address.
	handoffs map[string]*handoff

	// used are the addresses of the iDRACs whose fans gpsu may have set, in this
	// run or an earlier one. An iDRAC that took its fans back isn't one of them.
	used map[string]bool

	// cfg is the configuration.
	cfg Config

	// running waits for every controller.
	running sync.WaitGroup

	// changing lets one change of the servers run at a time. It is held while a
	// controller stops. Nothing a controller calls may therefore take it. It is
	// locked before mu.
	changing sync.Mutex

	// mu guards every other field but the configuration, and each handoff's fields.
	// The context and the members change only while changing is held too. Holding
	// changing is therefore enough to read them.
	mu sync.Mutex
}

// member is one server and its controller.
type member struct {
	// controller runs the server's fans.
	controller *control.Controller

	// session is the controller's session with the BMC.
	session *session

	// worker runs the controller. It is nil until the controller starts.
	worker *worker

	// spec describes the server.
	spec Spec
}

// session is a server's session with its BMC. It remembers whether the server's
// login works.
type session struct {
	control.Session

	// works reports that the BMC answered a request. It does so only after a login. A
	// wrong password since then clears it.
	works atomic.Bool
}

// worker is work that runs until it ends or is stopped.
type worker struct {
	// cancel stops the work.
	cancel context.CancelFunc

	// done closes once the work has ended.
	done chan struct{}
}

// Log keys.
const (
	// keyServer names a server.
	keyServer = "server"

	// keyBMC names an iDRAC by its address.
	keyBMC = "bmc"
)

// Errors.
var (
	// ErrExists reports a server whose name the fleet already has.
	ErrExists = errors.New("fleet: a server with that name exists")

	// ErrUnknown reports a server the fleet does not have.
	ErrUnknown = errors.New("fleet: unknown server")

	// ErrPanic reports a controller that panicked.
	ErrPanic = errors.New("fleet: a controller panicked")
)

// New returns a fleet with no servers.
//
// Parameters:
//   - cfg: the fleet's configuration.
//
// Returns:
//   - *Fleet: the fleet.
func New(cfg Config) *Fleet {
	return &Fleet{
		ctx: nil, cancel: nil, members: map[string]*member{}, handoffs: map[string]*handoff{},
		used: map[string]bool{}, cfg: cfg, running: sync.WaitGroup{}, changing: sync.Mutex{}, mu: sync.Mutex{},
	}
}

// Add builds a server's controller and adds it. Its observers hear of it
// before it ticks. Once the fleet runs, the controller starts at once. A server in
// active mode pauses the retries of a handoff at its iDRAC. The handoff settles
// once the server's first command reaches the iDRAC.
//
// Parameters:
//   - spec: the server.
//
// Returns:
//   - error: [ErrExists], or a configuration the controller refuses.
func (f *Fleet) Add(spec *Spec) error {
	f.changing.Lock()
	defer f.changing.Unlock()

	return f.join(spec)
}

// Controller returns a server's controller.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - *control.Controller: the controller.
//   - bool: false for a server the fleet does not have.
func (f *Fleet) Controller(name string) (*control.Controller, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	found, ok := f.members[name]
	if !ok {
		return nil, false
	}

	return found.controller, true
}

// Names returns every server's name in order.
//
// Returns:
//   - []string: the names.
func (f *Fleet) Names() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Sorted(maps.Keys(f.members))
}

// Remove stops a server's controller and removes the server. The controller
// hands the fans back to the iDRAC and closes its session first. Its
// observers then hear of it. The fleet keeps handing the fans off when the
// iDRAC doesn't take them.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - error: [ErrUnknown], or a [*HandoffError] while the iDRAC hasn't taken
//     the fans.
func (f *Fleet) Remove(name string) error {
	f.changing.Lock()
	defer f.changing.Unlock()

	left, err := f.leave(name)
	if err != nil {
		return err
	}

	return f.due(left.spec.Session.Address)
}

// Replace stops a server's controller and starts one for its new
// configuration. The old one hands the fans back first. Two controllers
// therefore never run for the server.
//
// Parameters:
//   - spec: the server's new configuration. Its name names the server.
//
// Returns:
//   - error: [ErrUnknown], or a configuration the controller refuses. The old
//     controller then keeps running. A [*HandoffError] says that the old
//     iDRAC hasn't taken the fans and that gpsu doesn't control them. The new
//     controller then runs all the same.
func (f *Fleet) Replace(spec *Spec) error {
	f.changing.Lock()
	defer f.changing.Unlock()

	// A configuration the controller would refuse leaves the old one running.
	err := spec.Control.Validate()
	if err != nil {
		return fmt.Errorf("server %s: %w", spec.Control.Name, err)
	}

	old, err := f.leave(spec.Control.Name)
	if err != nil {
		return err
	}

	err = f.join(spec)
	if err != nil {
		return err
	}

	return f.due(old.spec.Session.Address)
}

// Run starts every controller and waits until ctx ends. Every controller
// then hands its fans back. Controllers added while it runs start at once.
//
// Parameters:
//   - ctx: ends the controllers.
func (f *Fleet) Run(ctx context.Context) {
	runCtx, cancel := context.WithCancel(ctx)

	f.changing.Lock()
	f.mu.Lock()

	f.ctx, f.cancel = runCtx, cancel //nolint:fatcontext // Controllers that join later run under it.

	for _, due := range f.handoffs {
		f.pursue(due)
	}

	for _, found := range f.members {
		f.used[found.spec.Session.Address] = true
	}

	f.mu.Unlock()

	for _, found := range f.members {
		f.start(found)
	}

	f.changing.Unlock()

	<-runCtx.Done()
	f.running.Wait()
	cancel()
}

// Session returns a running server's session with its BMC. Requests sent on
// it share the controller's login and its wait after a refused login.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - control.Session: the session.
//   - bool: false for a server the fleet does not have.
//
//nolint:ireturn // The session is whatever Connect made.
func (f *Fleet) Session(name string) (control.Session, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	found, ok := f.members[name]
	if !ok {
		return nil, false
	}

	return found.session.Session, true
}

// Spec returns a server's configuration.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - Spec: the configuration.
//   - bool: false for a server the fleet does not have.
func (f *Fleet) Spec(name string) (Spec, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	found, ok := f.members[name]
	if !ok {
		return Spec{}, false
	}

	return found.spec, true
}

// Specs returns every server's configuration in name order.
//
// Returns:
//   - []Spec: the configurations.
func (f *Fleet) Specs() []Spec {
	f.mu.Lock()
	defer f.mu.Unlock()

	specs := make([]Spec, 0, len(f.members))

	for _, name := range slices.Sorted(maps.Keys(f.members)) {
		specs = append(specs, f.members[name].spec)
	}

	return specs
}

// connect builds a server's controller and its session. Neither runs yet. The
// server gets one spelling of its address. Every server at an iDRAC is therefore
// found under the same address.
//
// Parameters:
//   - spec: the server.
//
// Returns:
//   - *member: the server.
//   - error: a configuration the controller refuses.
func (f *Fleet) connect(spec *Spec) (*member, error) {
	named := *spec

	named.Session.Address = lanplus.CanonicalAddress(spec.Session.Address)

	added := &member{
		controller: nil, session: &session{Session: f.cfg.Connect(&named), works: atomic.Bool{}}, worker: nil,
		spec: named,
	}

	controller, err := control.New(&named.Control, added.session, f.cfg.Log, settler{fleet: f, server: added})
	if err != nil {
		return nil, fmt.Errorf("server %s: %w", named.Control.Name, err)
	}

	added.controller = controller

	return added, nil
}

// join builds a server's controller, adds it, and starts it once the fleet runs.
// The caller keeps other servers from joining or leaving.
//
// Parameters:
//   - spec: the server.
//
// Returns:
//   - error: [ErrExists], or a configuration the controller refuses.
func (f *Fleet) join(spec *Spec) error {
	name := spec.Control.Name

	added, err := f.connect(spec)
	if err != nil {
		return err
	}

	f.mu.Lock()

	if _, ok := f.members[name]; ok {
		f.mu.Unlock()

		return fmt.Errorf("%w: %s", ErrExists, name)
	}

	f.members[name] = added
	f.mu.Unlock()

	for _, observer := range f.cfg.Observers {
		observer.Joined(&added.spec)
	}

	if f.ctx != nil {
		f.start(added)
	}

	return nil
}

// launch starts a server's work. A panic is recovered once the work has cleaned
// up. A controller has then handed its fans back. The panic stops every
// controller. A crash therefore leaves none in manual mode. The caller holds
// the lock.
//
// Parameters:
//   - parent: the fleet's running context.
//   - server: the server.
//   - work: the work. Its context ends when the worker is stopped.
//
// Returns:
//   - *worker: stops the work.
func (f *Fleet) launch(parent context.Context, server *member, work func(context.Context)) *worker {
	ctx, cancel := context.WithCancel(parent)
	launched := &worker{cancel: cancel, done: make(chan struct{})}

	f.running.Go(func() {
		defer close(launched.done)
		defer cancel()

		defer func() {
			recovered := recover()
			if recovered == nil {
				return
			}

			f.cfg.Panicked(fmt.Errorf("%w: %s: %v", ErrPanic, server.spec.Control.Name, recovered))
			f.cancel()
		}()

		work(ctx)
	})

	return launched
}

// leave stops a server's controller and removes the server. The caller keeps
// other servers from joining or leaving.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - *member: the server as it ran.
//   - error: [ErrUnknown].
func (f *Fleet) leave(name string) (*member, error) {
	f.mu.Lock()

	found, ok := f.members[name]
	if !ok {
		f.mu.Unlock()

		return nil, fmt.Errorf("%w: %s", ErrUnknown, name)
	}

	delete(f.members, name)
	f.mu.Unlock()

	found.worker.stop()

	for _, observer := range f.cfg.Observers {
		observer.Left(name)
	}

	return found, nil
}

// start runs a server's controller. One in active mode first suspends a handoff
// that is due at its iDRAC. The caller keeps servers from joining or leaving.
//
// Parameters:
//   - found: the server.
func (f *Fleet) start(found *member) {
	if !found.spec.Control.Passive {
		f.suspend(found.spec.Session.Address)
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	found.worker = f.launch(f.ctx, found, func(ctx context.Context) {
		defer f.stopped(found)

		found.controller.Run(ctx)
	})
}

// stopped notes whether a handoff is due once a controller has stopped. An iDRAC
// whose fans gpsu never set has nothing to take back. One example is a mistyped
// address that an admin corrects. An iDRAC that already took its fans has nothing
// to take back either, unless another server there left a handoff.
//
// Parameters:
//   - found: the server.
func (f *Fleet) stopped(found *member) {
	f.checkSpeed(found)

	address, err := found.spec.Session.Address, found.controller.ReleaseErr()
	if err == nil {
		// A controller in passive mode can't tell who has the fans.
		if found.spec.Control.Passive {
			f.retain(found)
		} else {
			guid := found.controller.Commanded()

			f.moved(address, guid)
			f.settle(address, f.handoffAt(address), guid)
		}

		return
	}

	guid, sent := found.controller.SentSpeed()

	f.mu.Lock()

	_, due := f.handoffs[address]

	// Active mode needs an administrator login. A rejected command therefore means that
	// the firmware blocks fan commands. An earlier run then set no speed either. A
	// handoff that is due shows that the firmware once took them.
	used := due || sent || f.used[address] && !dell.Rejected(err)

	f.used[address] = used

	f.mu.Unlock()

	if used {
		f.owe(&handoff{err: err, server: found, worker: nil, origin: found.spec.Control.Name, guid: guid})
	}
}

// administers reports whether the server logs in with the privilege that fan commands
// need. The login may never have worked.
//
// Returns:
//   - bool: false for a privilege below administrator.
func (m *member) administers() bool {
	return m.spec.Session.Privilege == ipmi.PrivilegeAdministrator
}

// identify asks the iDRAC at the server's address which one it is. It sends no fan
// command.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - ipmi.GUID: the iDRAC's GUID. It is zeros when the iDRAC didn't answer.
func (m *member) identify(ctx context.Context) ipmi.GUID {
	resp, err := m.session.Send(ctx, ipmi.Request{Data: nil, NetFn: ipmi.NetFnApp, Command: ipmi.CmdGetDeviceID})
	if err != nil {
		return ipmi.GUID{}
	}

	return resp.GUID
}

// proven reports whether the server's login is known to work for fan commands.
//
// Returns:
//   - bool: false until the iDRAC answered, and after it refused the password.
func (m *member) proven() bool {
	return m.administers() && m.session.works.Load()
}

// Send sends a request and notes whether the login works. Failures other than a
// wrong password can pass, such as an iDRAC with no free session. They change nothing.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - req: the request.
//
// Returns:
//   - ipmi.Response: the response for any completion code.
//   - error: a failed login or exchange.
func (s *session) Send(ctx context.Context, req ipmi.Request) (ipmi.Response, error) {
	resp, err := s.Session.Send(ctx, req)

	switch {
	case err == nil:
		s.works.Store(true)
	case errors.Is(err, lanplus.ErrAuthentication):
		s.works.Store(false)
	default:
	}

	return resp, err //nolint:wrapcheck // The session's own error reaches the controller.
}

// stop stops the work and waits until it has ended. It does nothing for work
// that never started.
func (w *worker) stop() {
	if w == nil {
		return
	}

	w.cancel()
	<-w.done
}
