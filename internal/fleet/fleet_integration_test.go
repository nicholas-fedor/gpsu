// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fleet_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/fleet"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
)

// interval is the time between the test controllers' ticks.
const interval = 5 * time.Second

// session is a fake BMC as a controller's session. It remembers closing.
type session struct {
	*fakebmc.Server

	// closed reports a closed session.
	closed bool
}

// Close records that the session closed.
//
// Returns:
//   - error: nil.
func (s *session) Close(context.Context) error {
	s.closed = true

	return nil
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

	// heard lists "+name" for each join and "-name" for each leave.
	heard []string
}

// Joined records a join.
func (o *observer) Joined(spec *fleet.Spec) {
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

// events returns what the observer heard.
//
// Returns:
//   - []string: the joins and leaves in order.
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

	// panics are the panics the fleet reported.
	panics []error

	// mu guards sessions and panics.
	mu sync.Mutex
}

// newHarness returns a fleet whose servers connect to fresh fake BMCs.
//
// Returns:
//   - *harness: the fleet and what it reports.
func newHarness() *harness {
	h := &harness{heard: &observer{}, record: &recorder{}, sessions: map[string]*session{}}
	h.fleet = fleet.New(fleet.Config{
		Connect: func(spec *fleet.Spec) control.Session {
			h.mu.Lock()
			defer h.mu.Unlock()

			link := &session{Server: fakebmc.New(fakebmc.Config{
				Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading(),
			})}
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

	return h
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
		Session: lanplus.Config{Address: name + ".example"},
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
		assert.True(t, h.session("r720").closed)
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
		assert.True(t, h.session("r730xd").closed)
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

		passive := spec(t, "r730xd")
		passive.Control.Passive = true
		require.NoError(t, h.fleet.Replace(passive))

		time.Sleep(interval)
		synctest.Wait()

		assert.False(t, first.Fans().Manual, "the old controller handed its fans back")
		assert.True(t, first.closed)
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

		passive := spec(t, "r730xd")
		passive.Session.Address = "new.example"
		passive.Control.Passive = true

		err := h.fleet.Replace(passive)
		require.ErrorIs(t, err, fakebmc.ErrDropped)
		require.ErrorContains(t, err, "the iDRAC at r730xd.example did not take its fans back")

		failed, ok := errors.AsType[*fleet.HandoffError](err)
		require.True(t, ok)
		assert.Equal(t, "r730xd.example", failed.Address, "the old iDRAC, not the new one")

		replaced, ok := h.fleet.Spec("r730xd")
		require.True(t, ok)
		assert.True(t, replaced.Control.Passive)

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
