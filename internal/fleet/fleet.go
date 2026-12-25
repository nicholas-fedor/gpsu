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

	"github.com/nicholas-fedor/gpsu/internal/control"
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

// Observer hears of servers joining and leaving the fleet. A call never runs
// while the fleet holds its lock. An observer may therefore look servers up.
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

	// Observers hear of servers joining and leaving.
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

	// cfg is the configuration.
	cfg Config

	// running waits for every controller.
	running sync.WaitGroup

	// mu guards ctx, cancel, and members.
	mu sync.Mutex
}

// HandoffError reports a controller that stopped without handing its fans
// back. They may keep the last speed gpsu set.
type HandoffError struct {
	// Err is why the iDRAC didn't take the fans.
	Err error

	// Address is where the controller reached the iDRAC. A replaced server's new
	// settings may name another.
	Address string
}

// member is one server and its controller.
type member struct {
	// controller runs the server's fans.
	controller *control.Controller

	// session is the controller's session with the BMC.
	session control.Session

	// cancel stops the controller. It is nil until the controller starts.
	cancel context.CancelFunc

	// done closes once the controller has stopped. It is nil until the
	// controller starts.
	done chan struct{}

	// spec describes the server.
	spec Spec
}

// Errors.
var (
	// ErrExists reports a server whose name the fleet already has.
	ErrExists = errors.New("fleet: a server with that name exists")

	// ErrUnknown reports a server the fleet does not have.
	ErrUnknown = errors.New("fleet: unknown server")

	// ErrPanic reports a controller that panicked.
	ErrPanic = errors.New("fleet: a controller panicked")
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

// New returns a fleet with no servers.
//
// Parameters:
//   - cfg: the fleet's configuration.
//
// Returns:
//   - *Fleet: the fleet.
func New(cfg Config) *Fleet {
	return &Fleet{
		ctx: nil, cancel: nil, members: map[string]*member{}, cfg: cfg, running: sync.WaitGroup{},
		mu: sync.Mutex{},
	}
}

// Add builds a server's controller and adds it. Its observers hear of it
// before it ticks. Once the fleet runs, the controller starts at once.
//
// Parameters:
//   - spec: the server.
//
// Returns:
//   - error: [ErrExists], or a configuration the controller refuses.
func (f *Fleet) Add(spec *Spec) error {
	name := spec.Control.Name

	session := f.cfg.Connect(spec)

	controller, err := control.New(&spec.Control, session, f.cfg.Log, f.cfg.Recorder)
	if err != nil {
		return fmt.Errorf("server %s: %w", name, err)
	}

	added := &member{controller: controller, session: session, cancel: nil, done: nil, spec: *spec}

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

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.ctx != nil && f.members[name] == added {
		f.start(f.ctx, added)
	}

	return nil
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

// Released returns each server's failure to hand its fans back when it
// stopped. Call it once Run has returned. It waits for a controller that
// joined while the fleet stopped to hand its fans back too.
//
// Returns:
//   - map[string]error: the failures by server name. A server that handed
//     its fans back has none.
func (f *Fleet) Released() map[string]error {
	f.running.Wait()

	f.mu.Lock()
	defer f.mu.Unlock()

	failed := map[string]error{}

	for name, found := range f.members {
		err := found.controller.ReleaseErr()
		if err != nil {
			failed[name] = err
		}
	}

	return failed
}

// Remove stops a server's controller and removes the server. The controller
// hands the fans back to the iDRAC and closes its session first. Its
// observers then hear of it.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - error: [ErrUnknown], or a [*HandoffError] for a server that left without
//     handing its fans back.
func (f *Fleet) Remove(name string) error {
	f.mu.Lock()

	found, ok := f.members[name]
	if !ok {
		f.mu.Unlock()

		return fmt.Errorf("%w: %s", ErrUnknown, name)
	}

	delete(f.members, name)
	f.mu.Unlock()

	if found.cancel != nil {
		found.cancel()
		<-found.done
	}

	for _, observer := range f.cfg.Observers {
		observer.Left(name)
	}

	err := found.controller.ReleaseErr()
	if err != nil {
		return &HandoffError{Err: err, Address: found.spec.Session.Address}
	}

	return nil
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
//     controller then keeps running. A [*HandoffError] is the old
//     controller's failure. The new one then runs all the same.
func (f *Fleet) Replace(spec *Spec) error {
	if _, ok := f.Spec(spec.Control.Name); !ok {
		return fmt.Errorf("%w: %s", ErrUnknown, spec.Control.Name)
	}

	// A configuration the controller would refuse leaves the old one running.
	err := spec.Control.Validate()
	if err != nil {
		return fmt.Errorf("server %s: %w", spec.Control.Name, err)
	}

	released := f.Remove(spec.Control.Name)

	err = f.Add(spec)
	if err != nil {
		return err
	}

	return released
}

// Run starts every controller and waits until ctx ends. Every controller
// then hands its fans back. Controllers added while it runs start at once.
//
// Parameters:
//   - ctx: ends the controllers.
func (f *Fleet) Run(ctx context.Context) {
	runCtx, cancel := context.WithCancel(ctx)

	f.mu.Lock()

	f.ctx, f.cancel = runCtx, cancel //nolint:fatcontext // Controllers that join later run under it.

	for _, found := range f.members {
		f.start(runCtx, found)
	}

	f.mu.Unlock()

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

	return found.session, true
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

// drive runs one controller. A panic is recovered once the controller has
// handed its fans back. The panic then stops every controller. A crash
// therefore leaves none in manual mode.
//
// Parameters:
//   - ctx: ends the controller.
//   - found: the server.
func (f *Fleet) drive(ctx context.Context, found *member) {
	defer close(found.done)

	defer func() {
		recovered := recover()
		if recovered == nil {
			return
		}

		f.cfg.Panicked(fmt.Errorf("%w: %s: %v", ErrPanic, found.spec.Control.Name, recovered))
		f.cancel()
	}()

	found.controller.Run(ctx)
}

// start starts a member's controller. The caller holds the lock.
//
// Parameters:
//   - parent: the fleet's running context.
//   - found: the server.
func (f *Fleet) start(parent context.Context, found *member) {
	ctx, cancel := context.WithCancel(parent)

	found.cancel, found.done = cancel, make(chan struct{})

	f.running.Go(func() { f.drive(ctx, found) })
}
