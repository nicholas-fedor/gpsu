// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fleet_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/dell"
	"github.com/nicholas-fedor/gpsu/internal/fleet"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
)

// interval is the time between the test controllers' ticks.
const interval = 5 * time.Second

// Usernames that change how a test BMC answers.
const (
	// mistyped is refused.
	mistyped = "mistyped"

	// speedless can take the fans. The BMC never answers its speeds.
	speedless = "speedless"
)

// setSpeed is the first data byte of Dell's command that sets a speed.
const setSpeed = 0x02

// session is a fake BMC as a controller's session. It remembers closing.
type session struct {
	*fakebmc.Server

	// closed are the times it closed.
	closed []time.Time

	// slow is how long closing takes.
	slow time.Duration

	// refused reports a login the BMC refuses.
	refused atomic.Bool

	// speedless loses the BMC's answer to each command that sets a speed.
	speedless bool

	// mu guards closed.
	mu sync.Mutex
}

// Send passes a request to the fake BMC unless the BMC refuses the login.
//
// Parameters:
//   - ctx: cancellation.
//   - req: the request.
//
// Returns:
//   - ipmi.Response: the response.
//   - error: the fake BMC's error or the refusal.
func (s *session) Send(ctx context.Context, req ipmi.Request) (ipmi.Response, error) {
	if s.refused.Load() {
		return ipmi.Response{}, lanplus.ErrAuthentication
	}

	if s.speedless && req.NetFn == ipmi.NetFnOEM && req.Command == dell.CmdFanControl &&
		bytes.HasPrefix(req.Data, []byte{setSpeed}) {
		return ipmi.Response{}, fakebmc.ErrDropped
	}

	return s.Server.Send(ctx, req)
}

// Close records when the session closed.
//
// Returns:
//   - error: nil.
func (s *session) Close(context.Context) error {
	time.Sleep(s.slow)

	s.mu.Lock()
	defer s.mu.Unlock()

	s.closed = append(s.closed, time.Now())

	return nil
}

// closings returns the times the session closed. A handoff closes it after each
// try.
//
// Returns:
//   - []time.Time: the times in order.
func (s *session) closings() []time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]time.Time(nil), s.closed...)
}

// logger discards everything.
type logger struct{}

// Debug discards a message.
func (logger) Debug(context.Context, string, ...any) {}

// Info discards a message.
func (logger) Info(context.Context, string, ...any) {}

// Warn discards a message.
func (logger) Warn(context.Context, string, ...any) {}

// recorder discards samples. It panics on a sample while panicking is set.
type recorder struct {
	// mu guards panicking.
	mu sync.Mutex

	// panicking makes the next sample panic.
	panicking bool
}

// Record panics while panicking is set.
func (r *recorder) Record(string, *control.Sample) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.panicking {
		panic("recorder broke")
	}
}

// observer keeps what it heard in order.
type observer struct {
	// mu guards heard.
	mu sync.Mutex

	// joining runs when a server joins, unless it is nil.
	joining func()

	// due returns the iDRACs whose handoffs are due now.
	due func() []string

	// told are the servers that the latest change of a handoff named.
	told []string

	// known are the iDRACs whose handoffs were due at the last change.
	known []string

	// heard lists "+name" for each join and "-name" for each leave. It lists
	// "due address" and "settled address" for each handoff.
	heard []string
}

// Joined records a join.
func (o *observer) Joined(spec *fleet.Spec) {
	if o.joining != nil {
		o.joining()
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	o.heard = append(o.heard, "+"+spec.Control.Name)
}

// Left records a leave.
func (o *observer) Left(name string) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.heard = append(o.heard, "-"+name)
}

// HandoffChanged records how the handoffs that are due changed.
//
// Parameters:
//   - servers: the servers that use the iDRAC.
func (o *observer) HandoffChanged(servers []string) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.told = servers

	due := o.due()

	for _, address := range due {
		if !slices.Contains(o.known, address) {
			o.heard = append(o.heard, "due "+address)
		}
	}

	for _, address := range o.known {
		if !slices.Contains(due, address) {
			o.heard = append(o.heard, "settled "+address)
		}
	}

	o.known = due
}

// events returns what the observer heard.
//
// Returns:
//   - []string: the joins, leaves, and handoffs in order.
func (o *observer) events() []string {
	o.mu.Lock()
	defer o.mu.Unlock()

	return append([]string(nil), o.heard...)
}

// harness is a fleet whose servers are fake BMCs.
type harness struct {
	// fleet is the fleet.
	fleet *fleet.Fleet

	// heard is the fleet's observer.
	heard *observer

	// record is the fleet's recorder.
	record *recorder

	// sessions are each server's latest session by name.
	sessions map[string]*session

	// bmcs are the fake BMCs by address.
	bmcs map[string]*fakebmc.Server

	// panics are the panics the fleet reported.
	panics []error

	// mu guards sessions, bmcs, and panics.
	mu sync.Mutex
}

// newHarness returns a fleet whose servers connect to fake BMCs. Servers with
// the same address share one.
//
// Returns:
//   - *harness: the fleet and what it reports.
func newHarness() *harness {
	h := &harness{
		heard: &observer{}, record: &recorder{}, sessions: map[string]*session{}, bmcs: map[string]*fakebmc.Server{},
	}
	h.fleet = fleet.New(fleet.Config{
		Connect: func(spec *fleet.Spec) control.Session {
			link := &session{
				Server: h.bmc(spec.Session.Address), speedless: spec.Session.Username == speedless,
			}
			link.refused.Store(spec.Session.Username == mistyped)

			h.mu.Lock()
			defer h.mu.Unlock()

			h.sessions[spec.Control.Name] = link

			return link
		},
		Log: logger{}, Recorder: h.record, Observers: []fleet.Observer{h.heard},
		Panicked: func(err error) {
			h.mu.Lock()
			defer h.mu.Unlock()

			h.panics = append(h.panics, err)
		},
	})
	h.heard.due = func() []string {
		due := h.fleet.Handoffs()
		addresses := make([]string, 0, len(due))

		for _, handoff := range due {
			addresses = append(addresses, handoff.Address)
		}

		return addresses
	}

	return h
}

// bmc returns the fake BMC at an address.
//
// Parameters:
//   - address: the address.
//
// Returns:
//   - *fakebmc.Server: the BMC.
func (h *harness) bmc(address string) *fakebmc.Server {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.bmcs[address] == nil {
		h.bmcs[address] = fakebmc.New(fakebmc.Config{
			Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading(),
		})
	}

	return h.bmcs[address]
}

// session returns a server's latest session.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - *session: the session.
func (h *harness) session(name string) *session {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.sessions[name]
}

// spec returns a server on the legacy template.
//
// Parameters:
//   - t: the test.
//   - name: the server's name.
//
// Returns:
//   - *fleet.Spec: the server.
func spec(t *testing.T, name string) *fleet.Spec {
	t.Helper()

	policy, err := control.Template(control.TemplateLegacy)
	require.NoError(t, err)

	return &fleet.Spec{
		Session: lanplus.Config{Address: name + ".example", Privilege: ipmi.PrivilegeAdministrator},
		Control: control.Config{
			Name: name, Sensors: control.DefaultSensors(), Policy: policy, Interval: interval,
			Limits: control.Limits{
				ReassertEvery: time.Minute, HandoffHold: time.Minute, MinPercent: 10, MaxPercent: 100,
				MaxFallPerMinute: 30, ReturnMargin: 3,
			},
		},
	}
}

// run runs the fleet until the returned function stops it.
//
// Parameters:
//   - h: the harness.
//
// Returns:
//   - func(): stops the fleet and waits for it.
func run(h *harness) func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		defer close(done)

		h.fleet.Run(ctx)
	}()

	return func() {
		cancel()
		<-done
	}
}

// passiveSpec returns a server in passive mode.
//
// Parameters:
//   - t: the test.
//   - name: the server's name.
//
// Returns:
//   - *fleet.Spec: the server.
func passiveSpec(t *testing.T, name string) *fleet.Spec {
	t.Helper()

	server := spec(t, name)
	server.Control.Passive = true

	return server
}

// strand runs a server until it controls its fans. Its BMC then stops
// answering, and the server switches to passive mode.
//
// Parameters:
//   - t: the test.
//   - h: the harness. Its fleet runs.
//   - name: the server's name.
//
// Returns:
//   - *session: the session of the controller that couldn't hand off.
func strand(t *testing.T, h *harness, name string) *session {
	t.Helper()

	require.NoError(t, h.fleet.Add(spec(t, name)))
	time.Sleep(interval)
	synctest.Wait()

	link := h.session(name)
	require.True(t, link.Fans().Manual)
	link.Drop(1 << 20)

	failed, ok := errors.AsType[*fleet.HandoffError](h.fleet.Replace(passiveSpec(t, name)))
	require.True(t, ok)
	require.ErrorIs(t, failed, fakebmc.ErrDropped)
	assert.Contains(t, failed.Users, name)
	assert.True(t, h.fleet.HandoffDue(name))

	return link
}

// TestFleetLifecycle covers servers that join before and while the fleet
// runs. Each controller takes its fans. A server that leaves hands its fans
// back and closes its session before its observers hear of it. Stopping the
// fleet hands back the rest.
func TestFleetLifecycle(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		require.NoError(t, h.fleet.Add(spec(t, "r730xd")))

		stop := run(h)

		require.NoError(t, h.fleet.Add(spec(t, "r720")))
		time.Sleep(interval)
		synctest.Wait()

		assert.Equal(t, []string{"r720", "r730xd"}, h.fleet.Names())
		assert.True(t, h.session("r730xd").Fans().Manual)
		assert.True(t, h.session("r720").Fans().Manual)

		_, ok := h.fleet.Controller("r720")
		assert.True(t, ok)

		link, ok := h.fleet.Session("r720")
		require.True(t, ok)
		assert.Same(t, h.session("r720"), link, "the session is the controller's own")

		require.NoError(t, h.fleet.Remove("r720"))
		assert.False(t, h.session("r720").Fans().Manual, "the fans went back to the iDRAC")
		assert.NotEmpty(t, h.session("r720").closings())
		assert.Equal(t, []string{"r730xd"}, h.fleet.Names())

		_, ok = h.fleet.Controller("r720")
		assert.False(t, ok)

		_, ok = h.fleet.Session("r720")
		assert.False(t, ok)

		stop()

		assert.False(t, h.session("r730xd").Fans().Manual)
		assert.Empty(t, h.fleet.Released())
		assert.Equal(t, []string{"+r730xd", "+r720", "-r720"}, h.heard.events())
	})
}

// TestFleetJoinsLate covers a server that joins after the fleet stopped. A
// request that adds one can still run then. Released waits until its
// controller has handed its fans back and closed its session.
func TestFleetJoinsLate(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()

		run(h)()

		require.NoError(t, h.fleet.Add(spec(t, "r730xd")))
		assert.Empty(t, h.fleet.Released())
		assert.False(t, h.session("r730xd").Fans().Manual)
		assert.NotEmpty(t, h.session("r730xd").closings())
	})
}

// TestFleetReplace covers a server's new configuration. The old controller
// hands its fans back before the new one starts. A configuration the
// controller refuses leaves the old one running.
func TestFleetReplace(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		require.NoError(t, h.fleet.Add(spec(t, "r730xd")))

		stop := run(h)
		defer stop()

		time.Sleep(interval)
		synctest.Wait()

		first := h.session("r730xd")

		broken := spec(t, "r730xd")
		broken.Control.Interval = 0
		require.ErrorIs(t, h.fleet.Replace(broken), control.ErrConfig)
		assert.Same(t, first, h.session("r730xd"), "the old controller keeps running")

		require.NoError(t, h.fleet.Replace(passiveSpec(t, "r730xd")))

		time.Sleep(interval)
		synctest.Wait()

		assert.False(t, first.Fans().Manual, "the old controller handed its fans back")
		assert.NotEmpty(t, first.closings())
		assert.NotSame(t, first, h.session("r730xd"))

		replaced, ok := h.fleet.Spec("r730xd")
		require.True(t, ok)
		assert.True(t, replaced.Control.Passive)
		assert.Len(t, h.fleet.Specs(), 1)
		assert.Equal(t, []string{"+r730xd", "-r730xd", "+r730xd"}, h.heard.events())
	})
}

// TestFleetNotHandedBack covers a BMC that stops answering before its server
// restarts and before it leaves. The new controller runs with its new
// configuration all the same. The server that leaves is gone. Both say that the
// fans were not handed back. The restart moves the server to another iDRAC. Its
// failure names the old one, which may still hold the last speed.
func TestFleetNotHandedBack(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		require.NoError(t, h.fleet.Add(spec(t, "r730xd")))

		stop := run(h)
		defer stop()

		time.Sleep(interval)
		synctest.Wait()
		h.session("r730xd").Drop(1 << 20)

		passive := passiveSpec(t, "r730xd")
		passive.Session.Address = "new.example"

		err := h.fleet.Replace(passive)
		require.ErrorIs(t, err, fakebmc.ErrDropped)
		require.ErrorContains(t, err, "the iDRAC at r730xd.example did not take its fans back")

		failed, ok := errors.AsType[*fleet.HandoffError](err)
		require.True(t, ok)
		assert.Equal(t, "r730xd.example", failed.Address, "the old iDRAC, not the new one")
		assert.Empty(t, failed.Users)

		replaced, ok := h.fleet.Spec("r730xd")
		require.True(t, ok)
		assert.True(t, replaced.Control.Passive)

		assert.False(t, h.fleet.HandoffDue("r730xd"), "the server's own iDRAC has its fans")

		active := spec(t, "r730xd")
		require.NoError(t, h.fleet.Replace(active), "a passive controller has no fans to hand back")

		time.Sleep(interval)
		synctest.Wait()
		h.session("r730xd").Drop(1 << 20)

		_, ok = errors.AsType[*fleet.HandoffError](h.fleet.Remove("r730xd"))
		assert.True(t, ok)
		assert.Empty(t, h.fleet.Names())
	})
}

// TestFleetErrors covers a duplicate name, an unknown server, and a
// configuration the controller refuses.
func TestFleetErrors(t *testing.T) {
	t.Parallel()

	h := newHarness()
	require.NoError(t, h.fleet.Add(spec(t, "r730xd")))

	require.ErrorIs(t, h.fleet.Add(spec(t, "r730xd")), fleet.ErrExists)
	require.ErrorIs(t, h.fleet.Remove("r720"), fleet.ErrUnknown)
	require.ErrorIs(t, h.fleet.Replace(spec(t, "r720")), fleet.ErrUnknown)

	broken := spec(t, "r720")
	broken.Control.Interval = 0
	require.ErrorIs(t, h.fleet.Add(broken), control.ErrConfig)

	_, ok := h.fleet.Spec("r720")
	assert.False(t, ok)
}

// TestFleetPanic covers a controller that panics. It hands its fans back.
// The fleet then reports the panic and stops every controller.
func TestFleetPanic(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		require.NoError(t, h.fleet.Add(spec(t, "r730xd")))
		require.NoError(t, h.fleet.Add(spec(t, "r720")))

		done := make(chan struct{})

		go func() {
			defer close(done)

			h.fleet.Run(t.Context())
		}()

		time.Sleep(interval)
		synctest.Wait()

		h.record.mu.Lock()
		h.record.panicking = true
		h.record.mu.Unlock()

		<-done

		require.NotEmpty(t, h.panics)
		require.ErrorIs(t, h.panics[0], fleet.ErrPanic)
		assert.False(t, h.session("r730xd").Fans().Manual)
		assert.False(t, h.session("r720").Fans().Manual)
	})
}

// TestHandoffRetried covers a server switched to passive mode while its BMC
// doesn't answer. The fleet keeps handing the fans off. It stops once the iDRAC
// takes them.
func TestHandoffRetried(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()

		stop := run(h)
		link := strand(t, h, "r730xd")

		time.Sleep(10 * time.Minute)
		synctest.Wait()
		assert.True(t, link.Fans().Manual)
		assert.True(t, h.fleet.HandoffDue("r730xd"), "the BMC still doesn't answer")

		link.Drop(0)
		time.Sleep(time.Minute)
		synctest.Wait()
		assert.False(t, link.Fans().Manual, "the iDRAC took the fans")
		assert.False(t, h.fleet.HandoffDue("r730xd"))

		// Someone else's fan speed is left alone from now on.
		current := h.session("r730xd")
		tries := len(current.closings())

		time.Sleep(10 * time.Minute)
		synctest.Wait()
		assert.Len(t, current.closings(), tries)
		stop()
		assert.Empty(t, h.fleet.Released())
		assert.Equal(t, []string{
			"+r730xd", "due r730xd.example", "-r730xd", "+r730xd", "settled r730xd.example",
		}, h.heard.events())
	})
}

// TestHandoffWaits covers the wait before each retry. It starts at the server's
// reading interval and doubles up to a minute. A longer reading interval stays
// as it is. An iDRAC that refuses the login is therefore not asked every few
// seconds. A fleet that stops reports why the last try failed.
func TestHandoffWaits(t *testing.T) {
	t.Parallel()

	const second = time.Second

	for name, waits := range map[string][]time.Duration{
		"short interval": {5 * second, 10 * second, 20 * second, 40 * second, time.Minute, time.Minute},
		"long interval":  {2 * time.Minute, 2 * time.Minute, 2 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()

				server := passiveSpec(t, "r730xd")
				server.Control.Interval = waits[0]

				require.NoError(t, h.fleet.Add(server))

				link := h.session("r730xd")
				link.Drop(1 << 20)

				require.NoError(t, h.fleet.ResumeHandoff("r730xd.example"))

				stop := run(h)

				want, at := make([]time.Time, 0, len(waits)), time.Now()
				for _, wait := range waits {
					at = at.Add(wait)
					want = append(want, at)
				}

				time.Sleep(time.Until(at))
				synctest.Wait()
				assert.Equal(t, want, link.closings())
				stop()

				released := h.fleet.Released()
				require.Len(t, released, 1)
				require.ErrorIs(t, released[0], fakebmc.ErrDropped, "the last try says why")
			})
		})
	}
}

// TestHandoffLogin covers whose login hands the fans off once the iDRAC answers. The
// passive server that uses the iDRAC now has the current one. The login gpsu had
// before comes in when the current one is refused or can't send fan commands.
func TestHandoffLogin(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		username  string
		privilege ipmi.Privilege
		earlier   bool
	}{
		"corrected": {username: "corrected", privilege: ipmi.PrivilegeAdministrator},
		"mistyped":  {username: mistyped, privilege: ipmi.PrivilegeAdministrator, earlier: true},
		"operator":  {username: "corrected", privilege: ipmi.PrivilegeOperator, earlier: true},
		"user":      {username: "corrected", privilege: ipmi.PrivilegeUser, earlier: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()
				defer run(h)()

				old := strand(t, h, "r730xd")

				server := passiveSpec(t, "r730xd")
				server.Session.Username, server.Session.Privilege = test.username, test.privilege
				require.Error(t, h.fleet.Replace(server), "the handoff is still due")

				time.Sleep(10 * time.Minute)
				synctest.Wait()

				tries := len(old.closings())

				old.Drop(0)
				time.Sleep(time.Minute)
				synctest.Wait()
				assert.False(t, old.Fans().Manual)
				assert.Empty(t, h.fleet.Handoffs())
				assert.Equal(t, test.earlier, len(old.closings()) > tries)
			})
		})
	}
}

// TestHandoffLoginMistyped covers an admin who mistypes the login of a server in
// active mode while its iDRAC doesn't answer. The server then switches to passive
// mode. The login that set the fans still hands them off.
func TestHandoffLoginMistyped(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		defer run(h)()

		link := strand(t, h, "r730xd")
		active, passive := spec(t, "r730xd"), passiveSpec(t, "r730xd")
		active.Session.Username, passive.Session.Username = mistyped, mistyped

		require.NoError(t, h.fleet.Replace(active))
		time.Sleep(interval)
		synctest.Wait()
		require.Error(t, h.fleet.Replace(passive))

		link.Drop(0)
		time.Sleep(interval)
		synctest.Wait()
		assert.False(t, link.Fans().Manual)
		assert.Empty(t, h.fleet.Handoffs())
	})
}

// TestHandoffLoginHalfWay covers a login that took the fans although its iDRAC never
// confirmed a speed. An admin then edits the server's login while the iDRAC doesn't
// answer and removes the server. A mistyped login never replaces the one that worked.
// A newer one that worked too does.
func TestHandoffLoginHalfWay(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		username string
		newer    bool
	}{
		"mistyped": {username: mistyped}, "worked too": {username: speedless, newer: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()
				defer run(h)()

				server := spec(t, "r730xd")
				server.Session.Username = speedless
				require.NoError(t, h.fleet.Add(server))
				time.Sleep(interval)
				synctest.Wait()

				bmc, first := h.bmc("r730xd.example"), h.session("r730xd")
				require.True(t, bmc.Fans().Manual)
				bmc.Drop(1 << 20)

				server.Session.Username = test.username
				require.NoError(t, h.fleet.Replace(server))
				bmc.Drop(0)
				time.Sleep(interval)
				synctest.Wait()
				bmc.Drop(1 << 20)
				assert.NotContains(t, h.heard.events(), "settled r730xd.example")
				require.Error(t, h.fleet.Remove("r730xd"))

				second := h.session("r730xd")
				tries := len(second.closings())

				bmc.Drop(0)
				time.Sleep(interval)
				synctest.Wait()
				assert.False(t, bmc.Fans().Manual)
				assert.Empty(t, h.fleet.Handoffs())
				assert.Equal(t, test.newer, len(second.closings()) > tries)
				assert.Equal(t, !test.newer, len(first.closings()) > 1)
			})
		})
	}
}

// TestHandoffLoginPassive covers a server in passive mode that leaves while a handoff
// is due at its iDRAC. It is removed or gets a mistyped login. Its own login hands the
// fans off when that one worked, even once the iDRAC refuses the login that set them.
// The login that set them stays when the passive one never worked. It also stays when
// the passive one's password stopped working.
func TestHandoffLoginPassive(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		username string
		removed  bool
		changed  bool
	}{
		"removed": {username: "corrected", removed: true}, "edited": {username: "corrected"},
		"never worked":     {username: mistyped, removed: true},
		"password changed": {username: "corrected", removed: true, changed: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()
				defer run(h)()

				first := strand(t, h, "r730xd")
				server := passiveSpec(t, "r730xd")
				server.Session.Username = test.username
				require.Error(t, h.fleet.Replace(server))

				// The retries run 5 and 15 seconds after the failure. The iDRAC answers
				// only the reading after 10 seconds.
				time.Sleep(8 * time.Second)
				first.Drop(0)
				time.Sleep(3 * time.Second)
				synctest.Wait()
				first.Drop(1 << 20)
				require.True(t, first.Fans().Manual)

				if test.changed {
					h.session("r730xd").refused.Store(true)
				}

				first.refused.Store(!h.session("r730xd").refused.Load())

				time.Sleep(interval)
				synctest.Wait()

				if test.removed {
					require.Error(t, h.fleet.Remove("r730xd"))
				} else {
					server.Session.Username = mistyped
					require.Error(t, h.fleet.Replace(server))
				}

				first.Drop(0)
				time.Sleep(time.Minute)
				synctest.Wait()
				assert.False(t, first.Fans().Manual)
				assert.Empty(t, h.fleet.Handoffs())
			})
		})
	}
}

// TestHandoffLoginReadsOnly covers a handoff resumed for a server whose login can
// only read. The server then switches to active mode with an administrator login and
// is removed while its iDRAC doesn't answer. The administrator login hands the fans
// off.
func TestHandoffLoginReadsOnly(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		reader := passiveSpec(t, "r730xd")
		reader.Session.Privilege = ipmi.PrivilegeUser

		require.NoError(t, h.fleet.Add(reader))
		require.NoError(t, h.fleet.ResumeHandoff("r730xd.example"))

		defer run(h)()

		synctest.Wait()

		bmc, first := h.bmc("r730xd.example"), h.session("r730xd")
		bmc.Drop(1 << 20)

		require.NoError(t, h.fleet.Replace(spec(t, "r730xd")))
		require.Error(t, h.fleet.Remove("r730xd"))

		second := h.session("r730xd")
		reads, tries := len(first.closings()), len(second.closings())

		bmc.Drop(0)
		time.Sleep(interval)
		synctest.Wait()
		assert.Empty(t, h.fleet.Handoffs())
		assert.Len(t, first.closings(), reads)
		assert.Greater(t, len(second.closings()), tries)
	})
}

// TestHandoffNeverUsed covers a server at an address that never answered. gpsu
// never set fans there, so nothing is due once an admin corrects the address. A
// server that joined before the fleet ran is different. An earlier run may have
// set its fans, even when the server joined in passive mode. The same goes for a
// handoff kept from an earlier run.
func TestHandoffNeverUsed(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		early, passive, kept, due bool
	}{
		"mistyped": {}, "joined early": {early: true, due: true}, "handoff kept": {kept: true, due: true},
		"joined early in passive mode": {early: true, passive: true, due: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()
				h.bmc("r730xd.example").Drop(1 << 20)

				if test.early {
					first := spec(t, "r730xd")
					first.Control.Passive = test.passive
					require.NoError(t, h.fleet.Add(first))
				}

				stop := run(h)

				synctest.Wait()

				if test.passive {
					require.NoError(t, h.fleet.Replace(spec(t, "r730xd")))
				}

				if !test.early {
					require.NoError(t, h.fleet.Add(spec(t, "r730xd")))
				}

				if test.kept {
					require.NoError(t, h.fleet.ResumeHandoff("r730xd.example"))
				}

				time.Sleep(10 * interval)

				corrected := spec(t, "r730xd")
				corrected.Session.Address = "corrected.example"

				_, due := errors.AsType[*fleet.HandoffError](h.fleet.Replace(corrected))
				assert.Equal(t, test.due, due)

				time.Sleep(interval)
				stop()

				assert.Equal(t, test.due, len(h.fleet.Released()) == 1)
			})
		})
	}
}

// TestHandoffAlreadyTaken covers an iDRAC that took its fans back and then stops
// answering. A server that switches to active mode and back meanwhile never set
// them again. Nothing is due. The same goes for a handoff that needed a retry.
func TestHandoffAlreadyTaken(t *testing.T) {
	t.Parallel()

	for name, retried := range map[string]bool{"at once": false, "at a retry": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()

				stop := run(h)

				synctest.Wait()

				link := h.bmc("r730xd.example")

				if retried {
					strand(t, h, "r730xd")
					link.Drop(0)
					time.Sleep(interval)
				} else {
					require.NoError(t, h.fleet.Add(spec(t, "r730xd")))
					time.Sleep(interval)
					synctest.Wait()
					require.True(t, link.Fans().Manual)
					require.NoError(t, h.fleet.Replace(passiveSpec(t, "r730xd")))
				}

				synctest.Wait()
				require.False(t, link.Fans().Manual)
				link.Drop(1 << 20)

				require.NoError(t, h.fleet.Replace(spec(t, "r730xd")))
				time.Sleep(3 * interval)
				synctest.Wait()
				require.NoError(t, h.fleet.Replace(passiveSpec(t, "r730xd")))
				assert.False(t, h.fleet.HandoffDue("r730xd"))
				stop()
				assert.Empty(t, h.fleet.Released())
			})
		})
	}
}

// TestHandoffSameAddress covers an edit that only writes the address of the same
// iDRAC in another way. The handoff stays due for the server.
func TestHandoffSameAddress(t *testing.T) {
	t.Parallel()

	for _, address := range []string{"r730xd.example:623", "R730XD.example"} {
		t.Run(address, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()
				defer run(h)()

				link := strand(t, h, "r730xd")
				same := passiveSpec(t, "r730xd")
				same.Session.Address = address

				failed, ok := errors.AsType[*fleet.HandoffError](h.fleet.Replace(same))
				require.True(t, ok)
				assert.Equal(t, []string{"r730xd"}, failed.Users)
				assert.True(t, h.fleet.HandoffDue("r730xd"))

				same.Control.Passive = false
				require.NoError(t, h.fleet.Replace(same))
				link.Drop(0)
				time.Sleep(10 * time.Minute)
				synctest.Wait()
				assert.True(t, link.Fans().Manual, "gpsu controls the fans again")
			})
		})
	}
}

// TestHandoffRejected covers firmware that rejects Dell's fan commands. gpsu
// never took the fans, so nothing is due once the server switches to passive
// mode or gpsu stops. That also holds for a server that joined before the fleet
// ran.
func TestHandoffRejected(t *testing.T) {
	t.Parallel()

	for name, early := range map[string]bool{"joined early": true, "joined late": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()

				for _, server := range []string{"switched", "active"} {
					h.bmcs[server+".example"] = fakebmc.New(fakebmc.Config{
						Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading(), RejectDellCommands: true,
					})
				}

				add := func() {
					require.NoError(t, h.fleet.Add(spec(t, "switched")))
					require.NoError(t, h.fleet.Add(spec(t, "active")))
				}

				if early {
					add()
				}

				stop := run(h)

				synctest.Wait()

				if !early {
					add()
				}

				time.Sleep(10 * interval)
				synctest.Wait()

				require.NoError(t, h.fleet.Replace(passiveSpec(t, "switched")))
				assert.False(t, h.fleet.HandoffDue("switched"))
				stop()
				assert.Empty(t, h.fleet.Released())
			})
		})
	}
}

// TestHandoffRejectedLater covers an iDRAC that starts to reject the fan commands
// while a handoff is due. The login may have lost its privilege. The handoff stays
// due when the server switches to active mode and back. Its retries go on.
func TestHandoffRejectedLater(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		defer run(h)()

		strand(t, h, "r730xd")

		h.mu.Lock()
		h.bmcs["r730xd.example"] = fakebmc.New(fakebmc.Config{
			Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading(), RejectDellCommands: true,
		})
		h.mu.Unlock()

		require.NoError(t, h.fleet.Replace(spec(t, "r730xd")))
		time.Sleep(3 * interval)
		synctest.Wait()
		require.Error(t, h.fleet.Replace(passiveSpec(t, "r730xd")))
		assert.True(t, h.fleet.HandoffDue("r730xd"))
		assert.NotContains(t, h.heard.events(), "settled r730xd.example")

		passive := h.session("r730xd")
		tries := len(passive.closings())

		time.Sleep(interval)
		synctest.Wait()
		assert.Greater(t, len(passive.closings()), tries, "the retries go on")
	})
}

// TestHandoffOtherActive covers a server removed while its BMC doesn't answer.
// Another one in active mode uses the same iDRAC. No retry takes the fans from
// it. The handoff settles once that server's command reaches the iDRAC. One that
// then fails for that server too is due.
func TestHandoffOtherActive(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		twin := spec(t, "twin")
		twin.Session.Address = "r730xd.example"

		stop := run(h)

		require.NoError(t, h.fleet.Add(spec(t, "r730xd")))
		require.NoError(t, h.fleet.Add(twin))
		time.Sleep(interval)
		synctest.Wait()

		link := h.bmc("r730xd.example")
		link.Drop(1 << 20)
		require.NoError(t, h.fleet.Remove("r730xd"), "gpsu still controls the fans")
		assert.Equal(t, []string{"+r730xd", "+twin", "due r730xd.example", "-r730xd"}, h.heard.events())

		link.Drop(0)
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		assert.True(t, link.Fans().Manual)
		assert.Equal(t, []string{
			"+r730xd", "+twin", "due r730xd.example", "-r730xd", "settled r730xd.example",
		}, h.heard.events())

		link.Drop(1 << 20)
		require.Error(t, h.fleet.Remove("twin"))
		stop()
		assert.Len(t, h.fleet.Released(), 1)
	})
}

// TestHandoffOtherActiveStops covers two servers in active mode at one iDRAC that
// doesn't answer when gpsu stops. Both controllers stop, so neither keeps the
// fans. The handoff is due.
func TestHandoffOtherActiveStops(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		twin := spec(t, "twin")
		twin.Session.Address = "r730xd.example"

		require.NoError(t, h.fleet.Add(spec(t, "r730xd")))
		require.NoError(t, h.fleet.Add(twin))

		stop := run(h)

		time.Sleep(interval)
		synctest.Wait()

		h.bmc("r730xd.example").Drop(1 << 20)
		stop()

		released := h.fleet.Released()
		require.Len(t, released, 1)
		assert.Equal(t, []string{"r730xd", "twin"}, released[0].Users)
	})
}

// TestHandoffOtherOnAuto covers two servers in active mode at one iDRAC. One gave
// it the fans. The other then set a speed and left while the iDRAC didn't answer.
// The first one has nothing of its own to hand off when it leaves or gpsu stops.
// The other one's handoff still stays due.
func TestHandoffOtherOnAuto(t *testing.T) {
	t.Parallel()

	for name, stops := range map[string]bool{"removed": false, "stopped": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()
				twin := spec(t, "twin")
				twin.Session.Address = "r730xd.example"

				stop := run(h)
				defer stop()

				require.NoError(t, h.fleet.Add(twin))

				controller, ok := h.fleet.Controller("twin")
				require.True(t, ok)
				require.NoError(t, controller.SetOverride(&control.Override{
					Expires: time.Now().Add(time.Hour), Actor: "admin", Kind: control.OverrideAuto, Percent: 0,
				}))
				time.Sleep(interval)
				synctest.Wait()

				link := h.bmc("r730xd.example")
				require.False(t, link.Fans().Manual)

				require.NoError(t, h.fleet.Add(spec(t, "r730xd")))
				time.Sleep(interval)
				synctest.Wait()
				require.True(t, link.Fans().Manual)

				link.Drop(1 << 20)
				require.NoError(t, h.fleet.Remove("r730xd"), "the other server is in active mode")

				if stops {
					stop()
					assert.Len(t, h.fleet.Released(), 1)

					return
				}

				require.Error(t, h.fleet.Remove("twin"))
				link.Drop(0)
				time.Sleep(interval)
				synctest.Wait()
				assert.False(t, link.Fans().Manual)
				assert.Empty(t, h.fleet.Handoffs())
			})
		})
	}
}

// TestHandoffActiveUnreachable covers a server that switches back to active mode
// while its iDRAC still doesn't answer. Its commands never reach the iDRAC, so the
// handoff stays due. The retries go on once the server switches to passive mode or
// is removed. An iDRAC that answers again just then takes the fans at once. A fleet
// that stops first reports the handoff.
func TestHandoffActiveUnreachable(t *testing.T) {
	t.Parallel()

	for _, then := range []string{"switched", "removed", "answers", "stopped"} {
		t.Run(then, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()
				stop := run(h)

				defer stop()

				link := strand(t, h, "r730xd")

				require.NoError(t, h.fleet.Replace(spec(t, "r730xd")))
				time.Sleep(10 * interval)
				synctest.Wait()
				assert.NotContains(t, h.heard.events(), "settled r730xd.example")

				switch then {
				case "switched":
					require.Error(t, h.fleet.Replace(passiveSpec(t, "r730xd")))
				case "removed":
					require.Error(t, h.fleet.Remove("r730xd"))
				case "answers":
					link.Drop(0)
					require.NoError(t, h.fleet.Replace(passiveSpec(t, "r730xd")))
					assert.False(t, link.Fans().Manual)
					assert.Contains(t, h.heard.events(), "settled r730xd.example")

					return
				default:
					stop()
					assert.Len(t, h.fleet.Released(), 1)

					return
				}

				link.Drop(0)
				time.Sleep(interval)
				synctest.Wait()
				assert.False(t, link.Fans().Manual)
				assert.Contains(t, h.heard.events(), "settled r730xd.example")
			})
		})
	}
}

// TestHandoffTakenOver covers a server that gpsu controls again before its
// iDRAC took the fans. The retries end. They never take the fans from the new
// controller. The handoff settles once that controller's command reaches the
// iDRAC.
func TestHandoffTakenOver(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		defer run(h)()

		link := strand(t, h, "r730xd")
		passive := h.session("r730xd")

		require.NoError(t, h.fleet.Replace(spec(t, "r730xd")), "gpsu controls the fans again")
		assert.False(t, h.fleet.HandoffDue("r730xd"))

		tries := len(link.closings()) + len(passive.closings())

		link.Drop(0)
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		assert.Equal(t, tries, len(link.closings())+len(passive.closings()), "nothing was sent on the old sessions")
		assert.True(t, link.Fans().Manual)
		assert.Equal(t, []string{
			"+r730xd", "due r730xd.example", "-r730xd", "+r730xd", "-r730xd", "+r730xd", "settled r730xd.example",
		}, h.heard.events())
	})
}

// TestHandoffTakenTwice covers an iDRAC that takes the fans just as a server in
// active mode joins there. The new controller waits for the retry to end. Its
// first command therefore comes last. The handoff settles once.
func TestHandoffTakenTwice(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		defer run(h)()

		link := strand(t, h, "r730xd")
		require.Error(t, h.fleet.Remove("r730xd"))

		link.slow = time.Minute
		link.Drop(0)
		time.Sleep(interval)
		synctest.Wait()
		require.False(t, link.Fans().Manual, "the iDRAC took the fans")

		joined := spec(t, "new")
		joined.Session.Address = "r730xd.example"
		require.NoError(t, h.fleet.Add(joined))
		time.Sleep(interval)
		synctest.Wait()

		assert.True(t, link.Fans().Manual)
		assert.Equal(t, []string{
			"+r730xd", "due r730xd.example", "-r730xd", "+r730xd", "-r730xd", "+new", "settled r730xd.example",
		}, h.heard.events())
	})
}

// TestHandoffRemoved covers a server removed while its handoff is due. The
// removal says so, and the retries go on. A fleet that stops first reports the
// handoffs that are left in name order.
func TestHandoffRemoved(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()

		stop := run(h)
		taken, left := strand(t, h, "r730xd"), strand(t, h, "r720")

		strand(t, h, "r620")

		failed, ok := errors.AsType[*fleet.HandoffError](h.fleet.Remove("r730xd"))
		require.True(t, ok)
		assert.Equal(t, "r730xd.example", failed.Address)
		assert.Empty(t, failed.Users)
		assert.False(t, h.fleet.HandoffDue("r730xd"), "the fleet doesn't have the server")

		_, ok = errors.AsType[*fleet.HandoffError](h.fleet.Remove("r720"))
		require.True(t, ok)

		taken.Drop(0)
		time.Sleep(time.Minute)
		synctest.Wait()
		assert.False(t, taken.Fans().Manual)

		stop()

		assert.True(t, left.Fans().Manual)

		released := h.fleet.Released()
		require.Len(t, released, 2)
		assert.Equal(t, "r620.example", released[0].Address)
		assert.Equal(t, []string{"r620"}, released[0].Users)
		assert.Equal(t, "r720.example", released[1].Address)
		assert.Empty(t, released[1].Users)
		require.ErrorIs(t, released[1], fakebmc.ErrDropped)
	})
}

// TestHandoffOtherName covers a server removed while its handoff is due. Another
// one in passive mode already uses the same iDRAC. The fleet then names that
// server, because it still has a login for the iDRAC. A restarted fleet resumes
// the handoff with that login.
func TestHandoffOtherName(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		twin := passiveSpec(t, "twin")
		twin.Session.Address = "r730xd.example"

		require.NoError(t, h.fleet.Add(twin))

		stop := run(h)
		strand(t, h, "r730xd")

		failed, ok := errors.AsType[*fleet.HandoffError](h.fleet.Remove("r730xd"))
		require.True(t, ok)
		assert.Equal(t, "twin", failed.Server)
		assert.Equal(t, []string{"twin"}, failed.Users)
		stop()

		released := h.fleet.Released()
		require.Len(t, released, 1)
		assert.Equal(t, "twin", released[0].Server)
		assert.Equal(t, []string{"twin"}, released[0].Users)

		restarted := newHarness()
		restarted.bmcs = h.bmcs
		h.bmc("r730xd.example").Drop(0)

		require.NoError(t, restarted.fleet.Add(twin))
		require.NoError(t, restarted.fleet.ResumeHandoff("r730xd.example"))

		defer run(restarted)()

		time.Sleep(interval)
		synctest.Wait()
		assert.False(t, h.bmc("r730xd.example").Fans().Manual)
		assert.False(t, restarted.fleet.HandoffDue("twin"))
	})
}

// TestHandoffSharedIDRAC covers several servers at the iDRAC of a stored handoff.
// The login of an administrator comes before another one. The handoff waits while
// a server in active mode uses the iDRAC. No server then shows it as due.
func TestHandoffSharedIDRAC(t *testing.T) {
	t.Parallel()

	const address = "bmc.example"

	h := newHarness()

	for _, name := range []string{"operator", "root"} {
		server := passiveSpec(t, name)
		server.Session.Address = address

		if name == "operator" {
			server.Session.Privilege = ipmi.PrivilegeOperator
		}

		require.NoError(t, h.fleet.Add(server))
	}

	require.NoError(t, h.fleet.ResumeHandoff(address))
	assert.True(t, h.fleet.HandoffDue("operator"))

	released := h.fleet.Released()
	require.Len(t, released, 1)
	assert.Equal(t, "root", released[0].Server)
	assert.Equal(t, []string{"operator", "root"}, released[0].Users)

	active := spec(t, "running")
	active.Session.Address = address
	require.NoError(t, h.fleet.Add(active))
	assert.False(t, h.fleet.HandoffDue("operator"))
	assert.False(t, h.fleet.HandoffDue("running"))
	assert.Len(t, h.fleet.Released(), 1, "no command reached the iDRAC yet")
}

// TestHandoffResumedAgain covers a handoff that is resumed while its retries already
// run. The retries go on as before. No second round of them starts.
func TestHandoffResumedAgain(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		defer run(h)()

		strand(t, h, "r730xd")
		require.NoError(t, h.fleet.ResumeHandoff("r730xd.example"))

		time.Sleep(interval)
		synctest.Wait()
		assert.Len(t, h.session("r730xd").closings(), 1)
	})
}

// TestHandoffPaused covers a server in passive mode whose handoff is due. Another one
// in active mode joins at its iDRAC, sends no command that arrives, and leaves. The
// first server doesn't show the handoff meanwhile. The observers hear of both changes.
func TestHandoffPaused(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		defer run(h)()

		strand(t, h, "r730xd")

		active := spec(t, "active")
		active.Session.Address = "r730xd.example"

		require.NoError(t, h.fleet.Add(active))
		time.Sleep(interval)
		synctest.Wait()
		assert.Equal(t, []string{"active", "r730xd"}, h.heard.told)
		assert.False(t, h.fleet.HandoffDue("r730xd"))

		require.Error(t, h.fleet.Remove("active"))
		assert.Equal(t, []string{"r730xd"}, h.heard.told)
		assert.True(t, h.fleet.HandoffDue("r730xd"))
	})
}

// TestHandoffConfiguredLogin covers a stored handoff at the iDRAC of a server whose
// login can't send fan commands. The fleet hands off through the server's own
// session. It opens none with a higher privilege.
func TestHandoffConfiguredLogin(t *testing.T) {
	t.Parallel()

	h := newHarness()
	server := passiveSpec(t, "r730xd")
	server.Session.Privilege = ipmi.PrivilegeUser

	require.NoError(t, h.fleet.Add(server))

	joined := h.session("r730xd")

	require.NoError(t, h.fleet.ResumeHandoff("r730xd.example"))
	assert.True(t, h.fleet.HandoffDue("r730xd"))
	assert.Same(t, joined, h.session("r730xd"))
}

// TestHandoffKeptWhenReplacementLeaves covers a server that would take a handoff
// over. It is removed while it still joins. The handoff stays due, and no
// controller is left behind. The fleet makes one change at a time. A change that
// waits for another one doesn't count as idle for synctest. The test therefore
// runs in real time.
func TestHandoffKeptWhenReplacementLeaves(t *testing.T) {
	t.Parallel()

	h := newHarness()
	passive, active := passiveSpec(t, "old"), spec(t, "new")
	active.Session.Address = passive.Session.Address
	active.Control.Interval, passive.Control.Interval = time.Millisecond, time.Millisecond

	require.NoError(t, h.fleet.Add(passive))
	h.bmc(passive.Session.Address).Drop(1 << 20)
	require.NoError(t, h.fleet.ResumeHandoff(passive.Session.Address))

	defer run(h)()

	require.Error(t, h.fleet.Remove("old"))

	retried := h.session("old")
	require.Eventually(t, func() bool { return len(retried.closings()) > 0 }, 5*time.Second, time.Millisecond)

	left := make(chan error, 1)
	h.heard.joining = func() {
		go func() { left <- h.fleet.Remove("new") }()

		time.Sleep(50 * time.Millisecond)
	}

	require.NoError(t, h.fleet.Add(active))
	require.ErrorIs(t, <-left, fakebmc.ErrDropped, "the handoff is still due")

	link := h.session("new")
	link.Drop(0)
	assert.Never(t, func() bool { return link.Fans().Manual }, 100*time.Millisecond, time.Millisecond)
}

// TestFleetJoinsWhileStopping covers a server that still joins when the fleet has
// stopped. Its iDRAC doesn't answer. Released waits for the join and then names
// that iDRAC. It runs in real time as in
// [TestHandoffKeptWhenReplacementLeaves].
func TestFleetJoinsWhileStopping(t *testing.T) {
	t.Parallel()

	h := newHarness()
	running, joining := spec(t, "running"), spec(t, "joining")
	address := joining.Session.Address

	h.bmc(address).Drop(1 << 20)
	require.ErrorIs(t, h.fleet.ResumeHandoff(address), fleet.ErrUnknown, "an earlier run set the fans")
	require.NoError(t, h.fleet.Add(running))

	stop := run(h)
	link := h.session("running")
	require.Eventually(t, func() bool { return link.Fans().Manual }, 5*time.Second, time.Millisecond)

	released := make(chan []*fleet.HandoffError, 1)
	h.heard.joining = func() {
		stop()

		go func() { released <- h.fleet.Released() }()

		time.Sleep(50 * time.Millisecond)
	}

	require.NoError(t, h.fleet.Add(joining))

	left := <-released
	require.Len(t, left, 1)
	assert.Equal(t, address, left[0].Address)
}

// TestFleetStartsOnce covers a fleet that starts to run while a server joins.
// Only one controller runs for the server. Its fans therefore stay with the iDRAC
// once it left. It runs in real time as in
// [TestHandoffKeptWhenReplacementLeaves].
func TestFleetStartsOnce(t *testing.T) {
	t.Parallel()

	h := newHarness()
	server := spec(t, "r730xd")
	server.Control.Interval = time.Millisecond

	var stop func()

	h.heard.joining = func() {
		stop = run(h)

		time.Sleep(50 * time.Millisecond)
	}

	require.NoError(t, h.fleet.Add(server))

	defer func() { stop() }()

	link := h.session("r730xd")
	require.Eventually(t, func() bool { return link.Fans().Manual }, 5*time.Second, time.Millisecond)
	require.NoError(t, h.fleet.Remove("r730xd"))
	assert.Never(t, func() bool { return link.Fans().Manual }, 100*time.Millisecond, time.Millisecond)
}

// TestHandoffResumed covers a handoff that was due before the fleet ran. The
// fleet hands the fans off once it runs. It refuses one at an iDRAC that no
// server uses. One at the iDRAC of a server in active mode settles once that
// server commands the fans.
func TestHandoffResumed(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()

		require.NoError(t, h.fleet.Add(passiveSpec(t, "r730xd")))
		require.NoError(t, h.fleet.ResumeHandoff("r730xd.example"))
		require.NoError(t, h.fleet.ResumeHandoff("r730xd.example"), "it is due only once")
		assert.True(t, h.fleet.HandoffDue("r730xd"))

		require.ErrorIs(t, h.fleet.ResumeHandoff("old.example"), fleet.ErrUnknown)

		// A server that leaves before the fleet runs commanded nothing. Its handoff
		// stays due.
		require.NoError(t, h.fleet.Add(passiveSpec(t, "r650")))
		require.NoError(t, h.fleet.ResumeHandoff("r650.example"))
		require.NoError(t, h.fleet.Replace(spec(t, "r650")))
		require.Error(t, h.fleet.Remove("r650"))

		require.NoError(t, h.fleet.Add(passiveSpec(t, "r640")))
		require.NoError(t, h.fleet.ResumeHandoff("r640.example"))
		require.NoError(t, h.fleet.Replace(spec(t, "r640")))
		assert.False(t, h.fleet.HandoffDue("r640"))
		require.NoError(t, h.fleet.ResumeHandoff("r640.example"), "it is still the same handoff")

		stop := run(h)

		synctest.Wait()
		assert.Len(t, h.fleet.Specs(), 2)
		assert.True(t, h.session("r640").Fans().Manual)

		events := h.heard.events()
		assert.Equal(t, []string{
			"+r730xd", "due r730xd.example", "+r650", "due r650.example", "-r650", "+r650", "-r650",
			"+r640", "due r640.example", "-r640", "+r640", "settled r640.example",
		}, events)

		time.Sleep(interval)
		synctest.Wait()
		assert.False(t, h.fleet.HandoffDue("r730xd"))
		assert.ElementsMatch(t, []string{"settled r650.example", "settled r730xd.example"},
			h.heard.events()[len(events):])

		stop()

		assert.Empty(t, h.fleet.Released())
	})
}
