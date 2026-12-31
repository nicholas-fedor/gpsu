// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fleet_test

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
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

	// commandless can take the fans. The BMC never answers its fan commands.
	commandless = "commandless"
)

// The GUIDs of three iDRACs in the form Dell gives them.
const (
	// firstGUID is the one that had the address first.
	firstGUID = "DELL\x59\x00\x10\x33\x80\x51\xb6\xc0\x4f\x32\x57\x32"

	// secondGUID is the one that took the address over.
	secondGUID = "DELL\x32\x00\x10\x37\x80\x42\xb1\xc0\x4f\x34\x33\x4a"

	// thirdGUID is one that took it over after that.
	thirdGUID = "DELL\x47\x00\x10\x51\x80\x36\xb3\xc0\x4f\x38\x4b\x32"
)

// setSpeed is the first data byte of Dell's command that sets a speed.
const setSpeed = 0x02

// session is a fake BMC as a controller's session. It remembers closing.
type session struct {
	*fakebmc.Server

	// moved is the BMC that took over the address, or nil for none.
	moved atomic.Pointer[fakebmc.Server]

	// closed are the times it closed.
	closed []time.Time

	// slow is how long closing takes.
	slow time.Duration

	// refused reports a login the BMC refuses.
	refused atomic.Bool

	// speedless loses the BMC's answer to each command that sets a speed.
	speedless bool

	// commandless loses the BMC's answer to each of Dell's fan commands.
	commandless atomic.Bool

	// guid is the GUID of the BMC that took the last login. It is zeros while the session
	// isn't logged in.
	guid ipmi.GUID

	// mu guards closed and guid.
	mu sync.Mutex
}

// Send passes a request to the fake BMC unless the BMC refuses the login. A request that
// gets no answer names the BMC of the login that carried it. It ends that login.
//
// Parameters:
//   - ctx: cancellation.
//   - req: the request.
//
// Returns:
//   - ipmi.Response: the response.
//   - error: the fake BMC's error or the refusal.
func (s *session) Send(ctx context.Context, req ipmi.Request) (ipmi.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	guid := s.guid

	s.guid = ipmi.GUID{}

	if s.refused.Load() {
		return ipmi.Response{}, lanplus.ErrAuthentication
	}

	if req.NetFn == ipmi.NetFnOEM && req.Command == dell.CmdFanControl &&
		(s.commandless.Load() || s.speedless && bytes.HasPrefix(req.Data, []byte{setSpeed})) {
		return ipmi.Response{GUID: guid}, fakebmc.ErrDropped
	}

	resp, err := cmp.Or(s.moved.Load(), s.Server).Send(ctx, req)
	if err != nil {
		return ipmi.Response{GUID: guid}, err
	}

	s.guid = resp.GUID

	return resp, nil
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
	// "due address" and "settled address" for each handoff. It lists "lost name" when
	// another iDRAC took over the address of that server's.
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

// HandoffLost records an iDRAC that another one replaced.
//
// Parameters:
//   - server: the server gpsu ran at the earlier iDRAC.
func (o *observer) HandoffLost(server, _ string) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.heard = append(o.heard, "lost "+server)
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

// bmcOf returns a fake R730xd BMC.
//
// Parameters:
//   - guid: the BMC's GUID, or "" for zeros.
//   - rejects: whether it rejects Dell's fan commands.
//
// Returns:
//   - *fakebmc.Server: the BMC.
func bmcOf(guid string, rejects bool) *fakebmc.Server {
	cfg := fakebmc.Config{
		Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading(), RejectDellCommands: rejects,
	}
	copy(cfg.GUID[:], guid)

	return fakebmc.New(cfg)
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
			link.commandless.Store(spec.Session.Username == commandless)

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
		h.bmcs[address] = bmcOf("", false)
	}

	return h.bmcs[address]
}

// install puts a new fake BMC at an address. Servers that join later reach it.
//
// Parameters:
//   - address: the address.
//   - guid: the BMC's GUID, or "" for zeros.
//   - rejects: whether it rejects Dell's fan commands.
func (h *harness) install(address, guid string, rejects bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.bmcs[address] = bmcOf(guid, rejects)
}

// takeOver puts a new fake BMC at r730xd.example. A server that already runs there reaches
// it from its next request.
//
// Parameters:
//   - name: the server's name.
//   - guid: the BMC's GUID, or "" for zeros.
//   - rejects: whether it rejects Dell's fan commands.
func (h *harness) takeOver(name, guid string, rejects bool) {
	h.install("r730xd.example", guid, rejects)
	h.session(name).moved.Store(h.bmc("r730xd.example"))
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

// count returns how often an event was heard.
//
// Parameters:
//   - events: the events.
//   - event: the event to count.
//
// Returns:
//   - int: how often.
func count(events []string, event string) int {
	return len(slices.DeleteFunc(events, func(heard string) bool { return heard != event }))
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

// replaceUnanswered leaves a handoff due at one iDRAC. Another one then takes over the
// address. The server r640 runs there in active mode, but the new iDRAC never answers its
// fan commands. The earlier handoff stays due.
//
// Parameters:
//   - t: the test.
//   - h: the harness. Its fleet runs, and r730xd.example has the first iDRAC.
func replaceUnanswered(t *testing.T, h *harness) {
	t.Helper()

	strand(t, h, "r730xd")
	require.Error(t, h.fleet.Remove("r730xd"))
	h.install("r730xd.example", secondGUID, false)

	other := spec(t, "r640")
	other.Session.Address, other.Session.Username = "r730xd.example", commandless
	require.NoError(t, h.fleet.Add(other))
	synctest.Wait()

	due := h.fleet.Handoffs()
	require.Len(t, due, 1)
	require.Equal(t, ipmi.GUID([]byte(firstGUID)), due[0].GUID)
}

// assertUntouched checks that no speed of gpsu's is left at r730xd.example. The iDRAC there
// stops answering. A server that joins and leaves then never sets its fans, so nothing is
// due.
//
// Parameters:
//   - t: the test.
//   - h: the harness. Its fleet runs without a server at the address.
func assertUntouched(t *testing.T, h *harness) {
	t.Helper()

	h.bmc("r730xd.example").Drop(1 << 20)
	require.NoError(t, h.fleet.Add(spec(t, "r730xd")))
	time.Sleep(3 * interval)
	synctest.Wait()
	require.NoError(t, h.fleet.Remove("r730xd"))
	assert.Empty(t, h.fleet.Handoffs())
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

				require.NoError(t, h.fleet.ResumeHandoff("r730xd", "r730xd.example", ipmi.GUID{}))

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
				require.Error(t, h.fleet.Remove("r730xd"))

				// The iDRAC answers again before the new login's first reading.
				bmc.Drop(0)
				require.NoError(t, h.fleet.Add(server))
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
		require.NoError(t, h.fleet.ResumeHandoff("r730xd", "r730xd.example", ipmi.GUID{}))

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
					require.NoError(t, h.fleet.ResumeHandoff("r730xd", "r730xd.example", ipmi.GUID{}))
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

// TestHandoffGoneRejected covers an iDRAC that rejected every fan command until its server
// left. No earlier run can have set its fans either. Nothing is due there later.
func TestHandoffGoneRejected(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		h.install("r730xd.example", firstGUID, true)
		require.NoError(t, h.fleet.Add(spec(t, "r730xd")))

		defer run(h)()

		synctest.Wait()
		require.NoError(t, h.fleet.Remove("r730xd"))
		assertUntouched(t, h)
	})
}

// TestHandoffGoneReplaced covers an iDRAC that never confirmed its speed before another one
// took over the address. The new one rejects fan commands. Nothing is due there later.
func TestHandoffGoneReplaced(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		h.install("r730xd.example", firstGUID, false)

		unconfirmed := spec(t, "r730xd")
		unconfirmed.Session.Username = commandless
		require.NoError(t, h.fleet.Add(unconfirmed))

		defer run(h)()

		synctest.Wait()
		h.takeOver("r730xd", secondGUID, true)
		h.session("r730xd").commandless.Store(false)
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		require.Equal(t, 1, count(h.heard.events(), "lost r730xd"))

		h.bmc("r730xd.example").Drop(1 << 20)
		require.NoError(t, h.fleet.Remove("r730xd"))
		assertUntouched(t, h)
	})
}

// TestHandoffGoneMoved covers an iDRAC that took a command at a new address while its
// handoff was due at the earlier one. Nothing is due at the earlier one later.
func TestHandoffGoneMoved(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		h.install("r730xd.example", firstGUID, false)
		h.install("moved.example", firstGUID, false)

		defer run(h)()

		strand(t, h, "r730xd")
		require.Error(t, h.fleet.Remove("r730xd"))
		require.NoError(t, h.fleet.Add(spec(t, "moved")))
		synctest.Wait()
		require.Empty(t, h.fleet.Handoffs())
		assertUntouched(t, h)
	})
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
					h.install(server+".example", "", true)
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

		h.install("r730xd.example", "", true)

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
		require.NoError(t, restarted.fleet.ResumeHandoff("r730xd", "r730xd.example", ipmi.GUID{}))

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

	require.NoError(t, h.fleet.ResumeHandoff("old", address, ipmi.GUID{}))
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
		require.NoError(t, h.fleet.ResumeHandoff("r730xd", "r730xd.example", ipmi.GUID{}))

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

	require.NoError(t, h.fleet.ResumeHandoff("r730xd", "r730xd.example", ipmi.GUID{}))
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
	require.NoError(t, h.fleet.ResumeHandoff(passive.Control.Name, passive.Session.Address, ipmi.GUID{}))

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
	require.ErrorIs(t, h.fleet.ResumeHandoff("old", address, ipmi.GUID{}), fleet.ErrUnknown, "an earlier run set the fans")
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

// TestHandoffReplaced covers another iDRAC that answers at the address of one that
// hadn't taken its fans back. The handoff is lost at the first answer, whether the new
// iDRAC takes the command or not. The same goes once a server in active mode commands
// the new one. An iDRAC that gives no GUID counts as the same one.
func TestHandoffReplaced(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		guid                  string
		rejects, active, lost bool
	}{
		"replaced":                    {guid: secondGUID, lost: true},
		"replaced by one that blocks": {guid: secondGUID, rejects: true, lost: true},
		"replaced in active mode":     {guid: secondGUID, active: true, lost: true},
		"blocks in active mode":       {guid: secondGUID, active: true, rejects: true, lost: true},
		"the same":                    {guid: firstGUID},
		"the same in active mode":     {guid: firstGUID, active: true},
		"without a GUID":              {guid: ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()
				h.install("r730xd.example", firstGUID, false)

				defer run(h)()

				strand(t, h, "r730xd")

				due := h.fleet.Handoffs()
				require.Len(t, due, 1)
				assert.Equal(t, ipmi.GUID([]byte(firstGUID)), due[0].GUID)

				h.install("r730xd.example", test.guid, test.rejects)

				again := passiveSpec(t, "r730xd")
				again.Control.Passive = !test.active

				_ = h.fleet.Replace(again)

				time.Sleep(time.Minute)
				synctest.Wait()
				assert.Empty(t, h.fleet.Handoffs())
				assert.Contains(t, h.heard.events(), "settled r730xd.example")
				assert.Equal(t, test.lost, slices.Contains(h.heard.events(), "lost r730xd"))
			})
		})
	}
}

// TestHandoffReplacedResumed covers a stored handoff whose address another iDRAC took
// over while gpsu was stopped. A handoff stored without a GUID can't tell. The iDRAC that
// answers then takes its fans like any other.
func TestHandoffReplacedResumed(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		guid ipmi.GUID
		lost bool
	}{
		"with a GUID":    {guid: ipmi.GUID([]byte(firstGUID)), lost: true},
		"without a GUID": {guid: ipmi.GUID{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()
				h.install("r730xd.example", secondGUID, false)

				require.NoError(t, h.fleet.Add(passiveSpec(t, "r730xd")))
				require.NoError(t, h.fleet.ResumeHandoff("r730xd", "r730xd.example", test.guid))

				defer run(h)()

				synctest.Wait()
				require.True(t, h.fleet.HandoffDue("r730xd"))

				time.Sleep(interval)
				synctest.Wait()
				assert.Empty(t, h.fleet.Handoffs())
				assert.Len(t, h.session("r730xd").closings(), 1, "the iDRAC got the command")
				assert.Equal(t, test.lost, slices.Contains(h.heard.events(), "lost r730xd"))
			})
		})
	}
}

// TestHandoffReplacedUnconfirmed covers a server in active mode at the new iDRAC. That
// iDRAC lets gpsu take the fans but never confirms a speed. The earlier handoff is lost
// at its first answer. A new one is due only when the new iDRAC doesn't take its fans back
// either.
func TestHandoffReplacedUnconfirmed(t *testing.T) {
	t.Parallel()

	for name, silent := range map[string]bool{"takes its fans back": false, "falls silent": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()
				h.install("r730xd.example", firstGUID, false)

				defer run(h)()

				strand(t, h, "r730xd")
				h.install("r730xd.example", secondGUID, false)

				unconfirmed := spec(t, "r730xd")
				unconfirmed.Session.Username = speedless
				_ = h.fleet.Replace(unconfirmed)

				synctest.Wait()
				assert.Contains(t, h.heard.events(), "lost r730xd")

				if silent {
					h.bmc("r730xd.example").Drop(1 << 20)
				}

				_ = h.fleet.Replace(passiveSpec(t, "r730xd"))

				assert.Equal(t, 1, count(h.heard.events(), "lost r730xd"))

				due := h.fleet.Handoffs()
				if !silent {
					assert.Empty(t, due)

					return
				}

				require.Len(t, due, 1)
				assert.Equal(t, ipmi.GUID([]byte(secondGUID)), due[0].GUID)
			})
		})
	}
}

// TestHandoffReplacedUnreached covers a server that switches to active mode and back
// while its iDRAC doesn't answer. The handoff keeps the GUID it had.
func TestHandoffReplacedUnreached(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		h.install("r730xd.example", firstGUID, false)

		defer run(h)()

		strand(t, h, "r730xd")
		require.NoError(t, h.fleet.Replace(spec(t, "r730xd")))
		require.Error(t, h.fleet.Replace(passiveSpec(t, "r730xd")))

		due := h.fleet.Handoffs()
		require.Len(t, due, 1)
		assert.Equal(t, ipmi.GUID([]byte(firstGUID)), due[0].GUID)
	})
}

// TestHandoffKeepsKnownGUID covers a server in active mode whose iDRAC sends no GUID while
// a handoff is due there. The handoff keeps the GUID it had. It is therefore still lost
// when another iDRAC answers later.
func TestHandoffKeepsKnownGUID(t *testing.T) {
	t.Parallel()

	for name, unknown := range map[string]string{"zeros": "", "a run of FFh": strings.Repeat("\xFF", len(firstGUID))} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()
				h.install("r730xd.example", firstGUID, false)

				defer run(h)()

				strand(t, h, "r730xd")
				h.install("r730xd.example", unknown, false)

				unconfirmed := spec(t, "r730xd")
				unconfirmed.Session.Username = speedless
				_ = h.fleet.Replace(unconfirmed)

				synctest.Wait()
				h.bmc("r730xd.example").Drop(1 << 20)
				h.install("r730xd.example", secondGUID, false)
				require.Error(t, h.fleet.Replace(passiveSpec(t, "r730xd")))

				due := h.fleet.Handoffs()
				require.Len(t, due, 1)
				assert.Equal(t, ipmi.GUID([]byte(firstGUID)), due[0].GUID)

				time.Sleep(time.Minute)
				synctest.Wait()
				assert.Empty(t, h.fleet.Handoffs())
				assert.Equal(t, 1, count(h.heard.events(), "lost r730xd"))
			})
		})
	}
}

// TestHandoffReplacedOtherServer covers a removed server whose iDRAC another server's
// iDRAC replaced. The lost handoff names the removed server, because its fans may be
// stuck.
func TestHandoffReplacedOtherServer(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		h.install("r730xd.example", firstGUID, false)

		defer run(h)()

		strand(t, h, "r730xd")
		require.Error(t, h.fleet.Remove("r730xd"))
		h.install("r730xd.example", secondGUID, false)

		other := passiveSpec(t, "r640")
		other.Session.Address = "r730xd.example"
		require.NoError(t, h.fleet.Add(other))

		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Empty(t, h.fleet.Handoffs())
		assert.Contains(t, h.heard.events(), "lost r730xd")
	})
}

// TestHandoffReplacedLeaves covers a server that joined at the new iDRAC and left before
// the next try. That try uses its login, because it is the latest that worked. The lost
// handoff still names the server gpsu ran at the earlier iDRAC.
func TestHandoffReplacedLeaves(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		h.install("r730xd.example", firstGUID, false)

		defer run(h)()

		strand(t, h, "r730xd")
		require.Error(t, h.fleet.Remove("r730xd"))
		h.install("r730xd.example", secondGUID, false)

		other := passiveSpec(t, "r640")
		other.Session.Address = "r730xd.example"
		require.NoError(t, h.fleet.Add(other))
		synctest.Wait()
		require.Error(t, h.fleet.Remove("r640"), "the handoff is still due")

		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Empty(t, h.fleet.Handoffs())
		assert.Contains(t, h.heard.events(), "lost r730xd")
	})
}

// TestHandoffReplacedUnanswered covers a server in active mode at the new iDRAC. That
// iDRAC never answers a fan command, so its fans may have gpsu's speed too. The earlier
// handoff is lost once the server leaves. The new one names the server that left.
func TestHandoffReplacedUnanswered(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		h.install("r730xd.example", firstGUID, false)

		defer run(h)()

		replaceUnanswered(t, h)
		require.Error(t, h.fleet.Remove("r640"))

		due := h.fleet.Handoffs()
		require.Len(t, due, 1)
		assert.Equal(t, "r640", due[0].Origin)
		assert.Equal(t, ipmi.GUID([]byte(secondGUID)), due[0].GUID)
		assert.Equal(t, 1, count(h.heard.events(), "lost r730xd"))
	})
}

// TestHandoffReplacedTwice covers a third iDRAC that takes over the address from the
// second one. Neither of the earlier two took its fans back. The observers hear of each.
func TestHandoffReplacedTwice(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		h.install("r730xd.example", firstGUID, false)

		defer run(h)()

		replaceUnanswered(t, h)
		h.takeOver("r640", thirdGUID, false)
		h.session("r640").commandless.Store(false)

		time.Sleep(interval)
		synctest.Wait()
		assert.Empty(t, h.fleet.Handoffs())
		assert.Equal(t, 1, count(h.heard.events(), "lost r730xd"))
		assert.Equal(t, 1, count(h.heard.events(), "lost r640"))
	})
}

// TestHandoffReplacedReadsOnly covers a server at the new iDRAC whose login can only
// read. That login shows that another iDRAC answers. It sends no fan command.
func TestHandoffReplacedReadsOnly(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		h.install("r730xd.example", firstGUID, false)

		defer run(h)()

		strand(t, h, "r730xd")
		h.install("r730xd.example", secondGUID, false)

		reader := passiveSpec(t, "r730xd")
		reader.Session.Privilege = ipmi.PrivilegeUser
		require.Error(t, h.fleet.Replace(reader))

		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Empty(t, h.fleet.Handoffs())
		assert.Contains(t, h.heard.events(), "lost r730xd")
		assert.Empty(t, h.session("r730xd").closings(), "only a fan command closes the session")
	})
}

// TestHandoffReplacedOnce covers a handoff that is due while a server in active mode
// sends the same iDRAC an unconfirmed speed. Another iDRAC then takes over the address.
// The observers hear of the one lost iDRAC once.
func TestHandoffReplacedOnce(t *testing.T) {
	t.Parallel()

	for name, rejects := range map[string]bool{"takes its fans": false, "blocks fan commands": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()
				h.install("r730xd.example", firstGUID, false)

				defer run(h)()

				strand(t, h, "r730xd").Drop(0)

				unconfirmed := spec(t, "r730xd")
				unconfirmed.Session.Username = speedless
				_ = h.fleet.Replace(unconfirmed)

				synctest.Wait()

				h.takeOver("r730xd", secondGUID, rejects)

				_ = h.fleet.Replace(passiveSpec(t, "r730xd"))

				time.Sleep(3 * time.Minute)
				synctest.Wait()
				assert.Empty(t, h.fleet.Handoffs())
				assert.Contains(t, h.heard.events(), "settled r730xd.example")
				assert.Equal(t, 1, count(h.heard.events(), "lost r730xd"))
			})
		})
	}
}

// TestHandoffStaleGUID covers a server that last logged in to the iDRAC that had the
// address before. The iDRAC that has it now refuses its login or never answers on the
// earlier one. That says nothing about which iDRAC has the address, so the handoff there
// goes on with the other login.
func TestHandoffStaleGUID(t *testing.T) {
	t.Parallel()

	for name, fail := range map[string]func(*session){
		"refuses the login": func(stale *session) { stale.refused.Store(true) },
		"never answers":     func(stale *session) { stale.Drop(1 << 20) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()
				h.install("r730xd.example", firstGUID, false)

				defer run(h)()

				// Its next reading comes after the test, so the handoff finds its login open.
				stale := passiveSpec(t, "r640")
				stale.Session.Address = "r730xd.example"
				stale.Control.Interval = time.Hour
				require.NoError(t, h.fleet.Add(stale))
				synctest.Wait()

				fail(h.session("r640"))
				h.install("r730xd.example", secondGUID, false)

				link := strand(t, h, "r730xd")
				link.Drop(0)

				time.Sleep(time.Minute)
				synctest.Wait()
				assert.Empty(t, h.fleet.Handoffs())
				assert.NotEmpty(t, h.session("r640").closings(), "its login was tried")
				assert.False(t, link.Fans().Manual)
				assert.NotContains(t, h.heard.events(), "lost r730xd")
			})
		})
	}
}

// TestHandoffNewer covers a try that ends after a newer handoff became due at the same
// address. The iDRAC took its fans from that try, but a server in active mode took them
// again since. The newer handoff goes on.
func TestHandoffNewer(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		h.install("r730xd.example", firstGUID, false)
		h.install("moved.example", firstGUID, false)

		defer run(h)()

		link := strand(t, h, "r730xd")
		require.Error(t, h.fleet.Remove("r730xd"))

		link.slow = interval / 2
		link.Drop(0)
		time.Sleep(interval)
		synctest.Wait()
		require.False(t, link.Fans().Manual)
		require.Len(t, h.fleet.Handoffs(), 1, "the try hasn't ended")

		moved := spec(t, "moved")
		require.NoError(t, h.fleet.Add(moved))
		synctest.Wait()
		require.Empty(t, h.fleet.Handoffs(), "the iDRAC took a command at another address")

		require.NoError(t, h.fleet.Add(spec(t, "r730xd")))
		synctest.Wait()
		require.True(t, link.Fans().Manual)
		link.Drop(1 << 20)
		require.Error(t, h.fleet.Remove("r730xd"))

		tries := len(link.closings())

		time.Sleep(interval / 2)
		synctest.Wait()
		require.Len(t, link.closings(), tries+1, "the try has ended")
		assert.Len(t, h.fleet.Handoffs(), 1)
	})
}

// TestReplacedWhileActive covers another iDRAC that takes over the address of a server
// in active mode. No handoff was due. The earlier iDRAC still has gpsu's speed, so the
// observers hear of it once. The same goes when the server stops at that moment.
func TestReplacedWhileActive(t *testing.T) {
	t.Parallel()

	for name, removed := range map[string]bool{"keeps running": false, "is removed": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()
				h.install("r730xd.example", firstGUID, false)

				defer run(h)()

				require.NoError(t, h.fleet.Add(spec(t, "r730xd")))
				synctest.Wait()

				h.takeOver("r730xd", secondGUID, false)

				if removed {
					require.NoError(t, h.fleet.Remove("r730xd"))
				}

				time.Sleep(3 * time.Minute)
				synctest.Wait()
				assert.Empty(t, h.fleet.Handoffs())
				assert.Equal(t, 1, count(h.heard.events(), "lost r730xd"))
			})
		})
	}
}

// TestHandoffReplacedOrigin covers a stored handoff of a removed server. Another server
// has the address since, on another iDRAC. The lost handoff names the removed one.
func TestHandoffReplacedOrigin(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		h.install("r640.example", secondGUID, false)

		require.NoError(t, h.fleet.Add(passiveSpec(t, "r640")))
		require.NoError(t, h.fleet.ResumeHandoff("r730xd", "r640.example", ipmi.GUID([]byte(firstGUID))))

		due := h.fleet.Handoffs()
		require.Len(t, due, 1)
		assert.Equal(t, "r730xd", due[0].Origin)
		assert.Equal(t, "r640", due[0].Server)

		defer run(h)()

		time.Sleep(interval)
		synctest.Wait()
		assert.Contains(t, h.heard.events(), "lost r730xd")
	})
}

// TestHandoffOrigin covers which server a handoff names after another one in active mode
// used the address. That one is named only once its speed reached the same iDRAC.
func TestHandoffOrigin(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		origin string
		silent bool
	}{
		"never reached it": {origin: "r730xd", silent: true}, "set the fans": {origin: "r640"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()
				h.install("r730xd.example", firstGUID, false)

				defer run(h)()

				strand(t, h, "r730xd")
				require.Error(t, h.fleet.Remove("r730xd"))

				if !test.silent {
					h.bmc("r730xd.example").Drop(0)
				}

				other := spec(t, "r640")
				other.Session.Address, other.Session.Username = "r730xd.example", speedless
				require.NoError(t, h.fleet.Add(other))
				synctest.Wait()
				h.bmc("r730xd.example").Drop(1 << 20)
				require.Error(t, h.fleet.Remove("r640"))

				due := h.fleet.Handoffs()
				require.Len(t, due, 1)
				assert.Equal(t, test.origin, due[0].Origin)
			})
		})
	}
}

// TestHandoffMoved covers an iDRAC that got a new address while its handoff was due. A
// server in active mode controls its fans there, so the handoff at the earlier address
// ends. Another iDRAC that takes that address later is no loss. A handoff of another
// iDRAC goes on.
func TestHandoffMoved(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness()
		h.install("r730xd.example", firstGUID, false)
		h.install("r640.example", secondGUID, false)
		h.install("moved.example", firstGUID, false)

		defer run(h)()

		link := strand(t, h, "r730xd")
		strand(t, h, "r640")

		moved := spec(t, "r730xd")
		moved.Session.Address = "moved.example"
		require.Error(t, h.fleet.Replace(moved), "no command reached the new address yet")
		synctest.Wait()

		due := h.fleet.Handoffs()
		require.Len(t, due, 1)
		assert.Equal(t, "r640.example", due[0].Address)
		assert.Contains(t, h.heard.events(), "settled r730xd.example")

		tries := len(link.closings())

		link.moved.Store(h.bmc("r640.example"))
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		assert.Len(t, link.closings(), tries, "the retries ended")
		assert.NotContains(t, h.heard.events(), "lost r730xd")
	})
}

// TestHandoffMovedUntaken covers an iDRAC with a due handoff that got the address of
// another one with a due handoff. It answers there without taking a fan command. The
// other one's handoff is lost. Its own goes on, because its fans may still be stuck.
func TestHandoffMovedUntaken(t *testing.T) {
	t.Parallel()

	for name, privilege := range map[string]ipmi.Privilege{
		"rejects the command": ipmi.PrivilegeAdministrator, "is only read": ipmi.PrivilegeUser,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := newHarness()
				h.install("r730xd.example", firstGUID, false)
				h.install("r640.example", secondGUID, false)

				defer run(h)()

				strand(t, h, "r730xd")
				strand(t, h, "r640")

				h.install("r730xd.example", secondGUID, true)

				again := passiveSpec(t, "r730xd")
				again.Session.Privilege = privilege
				require.Error(t, h.fleet.Replace(again))

				time.Sleep(3 * time.Minute)
				synctest.Wait()

				due := h.fleet.Handoffs()
				require.Len(t, due, 1)
				assert.Equal(t, "r640.example", due[0].Address)
				assert.Contains(t, h.heard.events(), "lost r730xd")
			})
		})
	}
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
		require.NoError(t, h.fleet.ResumeHandoff("r730xd", "r730xd.example", ipmi.GUID{}))
		require.NoError(t, h.fleet.ResumeHandoff("r730xd", "r730xd.example", ipmi.GUID{}), "it is due only once")
		assert.True(t, h.fleet.HandoffDue("r730xd"))

		require.ErrorIs(t, h.fleet.ResumeHandoff("old", "old.example", ipmi.GUID{}), fleet.ErrUnknown)

		// A server that leaves before the fleet runs commanded nothing. Its handoff
		// stays due.
		require.NoError(t, h.fleet.Add(passiveSpec(t, "r650")))
		require.NoError(t, h.fleet.ResumeHandoff("r650", "r650.example", ipmi.GUID{}))
		require.NoError(t, h.fleet.Replace(spec(t, "r650")))
		require.Error(t, h.fleet.Remove("r650"))

		require.NoError(t, h.fleet.Add(passiveSpec(t, "r640")))
		require.NoError(t, h.fleet.ResumeHandoff("r640", "r640.example", ipmi.GUID{}))
		require.NoError(t, h.fleet.Replace(spec(t, "r640")))
		assert.False(t, h.fleet.HandoffDue("r640"))
		require.NoError(t, h.fleet.ResumeHandoff("r640", "r640.example", ipmi.GUID{}), "it is still the same handoff")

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
