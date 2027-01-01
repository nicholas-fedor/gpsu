// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control_test

import (
	"bytes"
	"cmp"
	"context"
	"math"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/dell"
	"github.com/nicholas-fedor/gpsu/internal/forecast"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// session adapts an in-process fake BMC to [control.Session].
type session struct {
	*fakebmc.Server

	// closed reports a closed session.
	closed bool

	// refuse makes every fan command fail while the sensors still read.
	refuse bool

	// silent drops every fan command while the sensors still read.
	silent bool

	// contended reports every reservation of the SDR repository as canceled.
	contended bool

	// powerless leaves each request for a power reading without an answer until its
	// context ends, or for 6 s.
	powerless bool

	// coolingless leaves each request about the PCIe cooling response without an answer
	// in the same way.
	coolingless bool

	// coolings is how many requests about the PCIe cooling response were sent.
	coolings int

	// delay is how long each request takes.
	delay time.Duration

	// answered runs after each fan command the BMC answered, or is nil. Another request on
	// the session can change where the next one goes at that moment.
	answered func()

	// guid is the GUID of the BMC that answered last.
	guid ipmi.GUID
}

// Close records that the controller closed its session.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: the reason ctx ended, or nil.
func (s *session) Close(ctx context.Context) error {
	s.closed = ctx.Err() == nil

	return ctx.Err()
}

// Send answers a request. It refuses or drops a fan command on demand.
//
// Parameters:
//   - ctx: cancellation for the request.
//   - req: the request.
//
// Returns:
//   - ipmi.Response: the response.
//   - error: the fake BMC's error.
func (s *session) Send(ctx context.Context, req ipmi.Request) (ipmi.Response, error) {
	power := req.NetFn == ipmi.NetFnGroupExtension && req.Command == dcmi.CmdGetPowerReading
	cooling := req.NetFn == ipmi.NetFnOEM && req.Command == dell.CmdPCIeCooling

	if cooling {
		s.coolings++
	}

	if s.refuse && req.NetFn == ipmi.NetFnOEM {
		return ipmi.Response{Code: ipmi.CompletionInvalidCommand, GUID: s.guid}, nil
	}

	if s.silent && req.NetFn == ipmi.NetFnOEM {
		return ipmi.Response{GUID: s.guid}, fakebmc.ErrDropped
	}

	if s.delay > 0 {
		select {
		case <-time.After(s.delay):
		case <-ctx.Done():
			return ipmi.Response{GUID: s.guid}, ctx.Err()
		}
	}

	if (s.powerless && power) || (s.coolingless && cooling) {
		select {
		case <-time.After(6 * time.Second):
			return ipmi.Response{GUID: s.guid}, fakebmc.ErrDropped
		case <-ctx.Done():
			return ipmi.Response{GUID: s.guid}, ctx.Err()
		}
	}

	if s.contended && req.Command == sdr.CmdGetSDR && req.NetFn == ipmi.NetFnStorage {
		return ipmi.Response{Code: ipmi.CompletionReservationInvalid, GUID: s.guid}, nil
	}

	resp, err := s.Server.Send(ctx, req)

	s.guid = resp.GUID

	if s.answered != nil && err == nil && req.NetFn == ipmi.NetFnOEM && req.Command == dell.CmdFanControl {
		s.answered()
	}

	return resp, err
}

// recorder keeps every sample. It panics on demand.
type recorder struct {
	// samples are the recorded samples.
	samples []control.Sample

	// mu guards samples.
	mu sync.Mutex

	// panicAt panics on this sample number when set. Samples count from 1.
	panicAt int
}

// Record keeps a sample.
//
// Parameters:
//   - server: unused.
//   - sample: the sample.
func (r *recorder) Record(_ string, sample *control.Sample) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.samples = append(r.samples, *sample)

	if len(r.samples) == r.panicAt {
		panic("recorder failure")
	}
}

// count returns how many samples were recorded.
//
// Returns:
//   - int: the count.
func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return len(r.samples)
}

// logger discards every message.
type logger struct{}

// Debug discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (logger) Debug(context.Context, string, ...any) {}

// Info discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (logger) Info(context.Context, string, ...any) {}

// Warn discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (logger) Warn(context.Context, string, ...any) {}

// testLimits keep speeds within 10 to 100 percent and reassert every minute.
var testLimits = control.Limits{
	ReassertEvery: time.Minute, HandoffHold: time.Minute,
	MinPercent: 10, MaxPercent: 100, MaxFallPerMinute: 30, ReturnMargin: 3,
}

// newController builds a controller for an R730xd-like fake BMC with the
// legacy template.
//
// Parameters:
//   - t: the test.
//   - bmc: the fake BMC's settings. Sensors and Power default to the
//     R730xd profile.
//   - passive: whether to run in passive mode.
//
// Returns:
//   - *control.Controller: the controller.
//   - *session: its session.
//   - *recorder: its recorder.
func newController(t *testing.T, bmc fakebmc.Config, passive bool) (*control.Controller, *session, *recorder) {
	t.Helper()

	return newLimited(t, bmc, passive, testLimits)
}

// newLimited builds a controller like [newController] with its own limits.
//
// Parameters:
//   - t: the test.
//   - bmc: the fake BMC's settings.
//   - passive: whether to run in passive mode.
//   - limits: the hard limits.
//
// Returns:
//   - *control.Controller: the controller.
//   - *session: its session.
//   - *recorder: its recorder.
func newLimited(
	t *testing.T, bmc fakebmc.Config, passive bool, limits control.Limits,
) (*control.Controller, *session, *recorder) {
	t.Helper()

	if bmc.Sensors == nil {
		bmc.Sensors = fakebmc.R730xdSensors()
	}

	if bmc.Power == nil {
		bmc.Power = fakebmc.R730xdPowerReading()
	}

	policy, err := control.Template(control.TemplateLegacy)
	require.NoError(t, err)

	link := &session{Server: fakebmc.New(bmc), closed: false, refuse: false}
	samples := &recorder{samples: nil, mu: sync.Mutex{}, panicAt: 0}

	controller, err := control.New(&control.Config{
		Name: "r730xd", Sensors: control.DefaultSensors(), Policy: policy, Limits: limits,
		Interval: 10 * time.Second, Passive: passive,
	}, link, logger{}, samples)
	require.NoError(t, err)

	return controller, link, samples
}

// TestTickControls covers a normal tick. It checks the readings and the
// legacy decision. The fans are taken over at that speed.
func TestTickControls(t *testing.T) {
	t.Parallel()

	controller, link, _ := newController(t, fakebmc.Config{}, false)

	sample := controller.Tick(t.Context())
	require.NoError(t, sample.ReadErr)
	require.NoError(t, sample.SendErr)

	assert.Equal(t, []float64{40, 42}, sample.Readings.CPUs)
	assert.Equal(t, []control.Temperature{
		{Name: "Temp", Role: control.RoleCPU, Celsius: 40, Number: fakebmc.R730xdCPU1},
		{Name: "Temp", Role: control.RoleCPU, Celsius: 42, Number: fakebmc.R730xdCPU2},
		{Name: "Inlet Temp", Role: control.RoleInlet, Celsius: 22, Number: fakebmc.R730xdInlet},
		{Name: "Exhaust Temp", Role: control.RoleExhaust, Celsius: 31, Number: fakebmc.R730xdExhaust},
	}, sample.Temperatures)
	assert.Equal(t, control.ModeManual, sample.Mode)
	assert.InDelta(t, 22, sample.Readings.Inlet, 0)
	assert.InDelta(t, 31, sample.Readings.Exhaust, 0)
	assert.Len(t, sample.Fans, 6)
	assert.InDelta(t, 3600, sample.Fans[0].RPM, 0)
	require.NotNil(t, sample.Power)
	assert.Equal(t, uint16(112), sample.Power.Current)

	assert.InDelta(t, 56, sample.Decision.ControlTemp, 0, "an average of 41 plus 15 for a 22-degree inlet")
	assert.Equal(t, control.Command{Mode: control.ModeManual, Percent: 11, Send: true}, sample.Command)
	assert.True(t, sample.Sent)
	assert.Equal(t, fakebmc.FanState{Speed: 11, Manual: true, PCIeCooling: true}, link.Fans())
}

// TestTickAnticipates covers a tick during load a forecast expects. With
// anticipation on, the ramp of 4 points per 10 W adds 16 points for 40 W
// to the legacy curve's 11 %. The fans take that speed.
func TestTickAnticipates(t *testing.T) {
	t.Parallel()

	policy, err := control.Template(control.TemplateLegacy)
	require.NoError(t, err)

	link := &session{Server: fakebmc.New(fakebmc.Config{
		Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading(),
	}), closed: false}
	controller, err := control.New(&control.Config{
		Name: "r730xd", Sensors: control.DefaultSensors(), Policy: policy, Limits: testLimits,
		Interval: 10 * time.Second, Passive: false,
		Anticipation: control.Anticipation{Trial: control.TrialOn, Ramp: 4, Lead: time.Minute},
	}, link, logger{}, &recorder{samples: nil, mu: sync.Mutex{}, panicAt: 0})
	require.NoError(t, err)

	now := time.Now().UTC()
	controller.SetForecast(&forecast.Forecast{Events: []forecast.Event{{
		Start: now.Sub(now.Truncate(24 * time.Hour)), Length: 10 * time.Minute, Rise: 40, Days: 5,
	}}})

	sample := controller.Tick(t.Context())
	require.NoError(t, sample.ReadErr)
	require.NotNil(t, sample.Ramp)
	assert.InDelta(t, 16, *sample.Ramp, 1e-9)
	assert.InDelta(t, 27, sample.Decision.Percent, 1e-9)
	assert.Equal(t, uint8(27), link.Fans().Speed)

	controller.SetForecast(nil)

	sample = controller.Tick(t.Context())
	assert.InDelta(t, 0, *sample.Ramp, 1e-9, "without a forecast nothing is expected")
}

// TestTickHandsOff covers a hot CPU handing control to the iDRAC at once.
// The fans stop short of 100 percent. So the iDRAC can run them faster.
func TestTickHandsOff(t *testing.T) {
	t.Parallel()

	limits := testLimits
	limits.MaxPercent = 90

	controller, link, _ := newLimited(t, fakebmc.Config{}, false, limits)
	controller.Tick(t.Context())

	link.SetReading(fakebmc.R730xdCPU1, 75, false)

	sample := controller.Tick(t.Context())
	assert.Equal(t, control.ReasonControlTemp, sample.Command.Reason)
	assert.False(t, link.Fans().Manual)
}

// TestTickMaximum covers a hot CPU with time at the maximum before a
// handoff. The fans run at the maximum under manual control.
func TestTickMaximum(t *testing.T) {
	t.Parallel()

	limits := testLimits
	limits.HandoffAfter = time.Minute

	controller, link, _ := newLimited(t, fakebmc.Config{}, false, limits)
	controller.Tick(t.Context())

	link.SetReading(fakebmc.R730xdCPU1, 75, false)

	sample := controller.Tick(t.Context())
	assert.Equal(t, control.Command{Reason: control.ReasonControlTemp, Mode: control.ModeManual, Percent: 100, Send: true},
		sample.Command)
	assert.Equal(t, fakebmc.FanState{Speed: 100, Manual: true, PCIeCooling: true}, link.Fans())
}

// TestTickEscalates covers a CPU that keeps rising at the maximum while the
// inlet stays steady at its own limit. The fans go to the iDRAC after a
// minute. The sample names the CPU's temperature rather than the inlet's, on
// that tick and while the iDRAC has the fans.
func TestTickEscalates(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		limits := testLimits
		limits.MaxPercent, limits.HandoffAfter = 90, time.Minute

		controller, link, _ := newLimited(t, fakebmc.Config{}, false, limits)

		link.SetReading(fakebmc.R730xdInlet, 38, false)
		link.SetReading(fakebmc.R730xdCPU1, 76, false)

		sample := controller.Tick(t.Context())
		assert.Equal(t, control.ReasonInlet, sample.Command.Reason)
		assert.True(t, link.Fans().Manual)

		time.Sleep(time.Minute)

		controller.Tick(t.Context())
		assert.True(t, link.Fans().Manual, "nothing is hotter than when the maximum began")

		link.SetReading(fakebmc.R730xdCPU1, 82, false)

		for range 2 {
			time.Sleep(10 * time.Second)

			sample = controller.Tick(t.Context())
			assert.Equal(t, control.ReasonControlTemp, sample.Command.Reason)
			assert.Equal(t, control.ReasonControlTemp, sample.Decision.Reason)
			assert.InDelta(t, sample.Decision.ControlTemp, sample.Decision.Temp, 1e-9)
			assert.False(t, link.Fans().Manual)
		}
	})
}

// TestTickEscalatesAgain covers a handoff for a rising temperature that the
// iDRAC refuses. The next tick hands off again without another minute at the
// maximum.
func TestTickEscalatesAgain(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		limits := testLimits
		limits.MaxPercent, limits.HandoffAfter = 90, time.Minute

		controller, link, _ := newLimited(t, fakebmc.Config{}, false, limits)

		link.SetReading(fakebmc.R730xdCPU1, 76, false)
		controller.Tick(t.Context())
		time.Sleep(time.Minute)

		link.SetReading(fakebmc.R730xdCPU1, 82, false)

		link.refuse = true
		sample := controller.Tick(t.Context())
		require.Error(t, sample.SendErr)
		assert.Equal(t, control.ModeAuto, sample.Command.Mode)

		link.refuse = false

		time.Sleep(10 * time.Second)

		sample = controller.Tick(t.Context())
		assert.Equal(t, control.ModeAuto, sample.Command.Mode)
		assert.False(t, link.Fans().Manual)
	})
}

// TestPassive covers passive mode. Decisions are made and recorded. The fans
// are never touched. Stopping leaves them alone too.
func TestPassive(t *testing.T) {
	t.Parallel()

	controller, link, samples := newController(t, fakebmc.Config{}, true)

	sample := controller.Tick(t.Context())
	assert.Equal(t, uint8(11), sample.Command.Percent)
	assert.False(t, sample.Sent)
	assert.True(t, sample.Passive)
	assert.False(t, link.Fans().Manual)
	assert.Equal(t, 1, samples.count())

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	controller.Run(ctx)

	assert.Zero(t, link.Fans().Speed, "no command was ever sent")
	assert.True(t, link.closed)
}

// TestReadFailure covers a failed read handing control to the iDRAC. The next
// tick discovers the sensors again and takes control back.
func TestReadFailure(t *testing.T) {
	t.Parallel()

	controller, link, _ := newController(t, fakebmc.Config{}, false)
	controller.Tick(t.Context())

	link.Drop(1)

	failed := controller.Tick(t.Context())
	require.ErrorIs(t, failed.ReadErr, fakebmc.ErrDropped)
	assert.Equal(t, control.ReasonReadFailed, failed.Command.Reason)
	assert.False(t, link.Fans().Manual)

	recovered := controller.Tick(t.Context())
	require.NoError(t, recovered.ReadErr)
	assert.Equal(t, control.ModeAuto, recovered.Command.Mode, "the handoff holds for a minute")
}

// TestReadFailureContended covers a handoff that failed with the read before it.
// Another client then keeps canceling gpsu's reservations of the sensor list. The
// next try of the handoff comes after 8 s.
func TestReadFailureContended(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, link, _ := newController(t, fakebmc.Config{}, false)

		controller.Tick(t.Context())
		require.True(t, link.Fans().Manual)

		link.Drop(1 << 20)

		sample := controller.Tick(t.Context())
		require.Error(t, sample.ReadErr)
		require.Error(t, sample.SendErr)

		link.Drop(0)

		link.contended, link.delay = true, time.Second

		sample = controller.Tick(t.Context())
		require.ErrorIs(t, sample.ReadErr, context.DeadlineExceeded)
		require.NoError(t, sample.SendErr)
		assert.Equal(t, 8*time.Second, sample.ReadDuration)
		assert.False(t, link.Fans().Manual)
	})
}

// TestReadPowerRetried covers a BMC that leaves the first power reading without an
// answer. The tick still sends its speed. The power joins the next tick's readings.
func TestReadPowerRetried(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, link, _ := newController(t, fakebmc.Config{}, false)

		link.powerless = true

		sample := controller.Tick(t.Context())
		require.NoError(t, sample.ReadErr)
		assert.Nil(t, sample.Power)
		assert.True(t, link.Fans().Manual)

		link.powerless = false

		sample = controller.Tick(t.Context())
		require.NoError(t, sample.ReadErr)
		require.NotNil(t, sample.Power)
		assert.Equal(t, uint16(112), sample.Power.Current)
	})
}

// TestReadPowerOverdue covers a failed handoff while the BMC leaves power readings
// without an answer. Finding the sensors takes part of the 8 s a read may take. The
// power reading gets only the rest. The speed that settles the handoff follows.
func TestReadPowerOverdue(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, link, _ := newController(t, fakebmc.Config{}, false)

		controller.Tick(t.Context())
		require.True(t, link.Fans().Manual)

		link.Drop(1 << 20)

		sample := controller.Tick(t.Context())
		require.Error(t, sample.SendErr)
		require.True(t, sample.Unsettled)

		link.Drop(0)

		link.powerless, link.delay = true, 100*time.Millisecond

		sample = controller.Tick(t.Context())
		require.NoError(t, sample.ReadErr)
		require.NoError(t, sample.SendErr)
		assert.Equal(t, 8*time.Second, sample.ReadDuration)
		assert.True(t, sample.Sent)
		assert.False(t, sample.Unsettled)
	})
}

// TestNoCPUSensor covers a repository without the selected CPU sensors: the
// read fails and control stays with the iDRAC.
func TestNoCPUSensor(t *testing.T) {
	t.Parallel()

	controller, _, _ := newController(t, fakebmc.Config{Sensors: fakebmc.R730xdSensors()[:2]}, false)

	sample := controller.Tick(t.Context())
	require.ErrorIs(t, sample.ReadErr, control.ErrNoCPUSensor)
	assert.Equal(t, control.ModeAuto, sample.Command.Mode)
}

// TestRefusedCommand covers an iDRAC that rejects Dell's commands: the
// failure is recorded and the command stays due.
func TestRefusedCommand(t *testing.T) {
	t.Parallel()

	controller, _, _ := newController(t, fakebmc.Config{RejectDellCommands: true}, false)

	first := controller.Tick(t.Context())
	require.Error(t, first.SendErr)
	assert.False(t, first.Sent)

	second := controller.Tick(t.Context())
	assert.True(t, second.Command.Send, "a command that failed is sent again")
}

// TestRefusedResend covers a due resend that fails while the sensors read. The
// confirmed speed stays and leaves no doubt. Every reading reports the failure
// until a resend reaches the BMC.
func TestRefusedResend(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, link, _ := newController(t, fakebmc.Config{}, false)

		first := controller.Tick(t.Context())
		require.True(t, first.Sent)

		time.Sleep(testLimits.ReassertEvery)

		link.refuse = true

		for range 2 {
			resent := controller.Tick(t.Context())
			require.NoError(t, resent.ReadErr)
			require.Error(t, resent.SendErr)
			assert.False(t, resent.Unsettled)
			assert.Equal(t, control.ModeManual, resent.Mode)
			assert.Equal(t, first.Percent, resent.Percent)

			time.Sleep(time.Second)
		}

		link.refuse = false

		settled := controller.Tick(t.Context())
		require.NoError(t, settled.SendErr)
		assert.True(t, settled.Sent)
	})
}

// TestTickStopping covers a tick whose context ended. Nothing is sent or
// recorded. The controller is stopping.
func TestTickStopping(t *testing.T) {
	t.Parallel()

	controller, link, samples := newController(t, fakebmc.Config{}, false)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	sample := controller.Tick(ctx)
	assert.False(t, sample.Sent)
	assert.Zero(t, samples.count())
	assert.False(t, link.Fans().Manual)
}

// TestRunTicksAndReleases covers the loop on a fake clock. It ticks at start
// and once per interval. On stop, the fans are handed back and the session is
// closed.
func TestRunTicksAndReleases(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, link, samples := newController(t, fakebmc.Config{}, false)

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})

		go func() {
			defer close(done)

			controller.Run(ctx)
		}()

		time.Sleep(25 * time.Second)
		synctest.Wait()

		assert.Equal(t, 3, samples.count(), "ticks at 0, 10, and 20 seconds")
		assert.True(t, link.Fans().Manual)

		cancel()
		<-done

		assert.False(t, link.Fans().Manual)
		assert.True(t, link.closed)
	})
}

// TestRunReleasesOnPanic covers a panic during a tick: the fans are handed
// back and the session closed before the panic continues.
func TestRunReleasesOnPanic(t *testing.T) {
	t.Parallel()

	controller, link, samples := newController(t, fakebmc.Config{}, false)
	samples.panicAt = 1

	assert.Panics(t, func() { controller.Run(t.Context()) })
	assert.False(t, link.Fans().Manual)
	assert.True(t, link.closed)
}

// TestNewRejectsInvalidConfig covers each part of the configuration New
// checks. Every part with a problem gets its own sentence.
func TestNewRejectsInvalidConfig(t *testing.T) {
	t.Parallel()

	policy, err := control.Template(control.TemplateQuiet)
	require.NoError(t, err)

	valid := control.Config{
		Name: "r730xd", Sensors: control.DefaultSensors(), Policy: policy, Limits: testLimits,
		Interval: time.Second, Passive: false,
	}

	for name, test := range map[string]struct {
		change func(*control.Config)
		want   string
	}{
		"policy":  {func(c *control.Config) { c.Policy.Hysteresis = -1 }, "The hysteresis can't be negative."},
		"limits":  {func(c *control.Config) { c.Limits.MaxFallPerMinute = 0 }, "The maximum slowdown per minute must be above 0%."},
		"sensors": {func(c *control.Config) { c.Sensors.CPUs = nil }, "Pick at least one CPU sensor."},
		"interval": {
			func(c *control.Config) { c.Interval = 0 }, "The reading interval must be longer than zero.",
		},
		"inlet": {
			func(c *control.Config) { c.Policy.RequireInlet, c.Sensors.Inlet = true, control.Selector{} },
			"This template needs an inlet sensor. Pick one.",
		},
		"two parts": {
			func(c *control.Config) { c.Policy.Hysteresis, c.Interval = -1, 0 },
			"The hysteresis can't be negative. The reading interval must be longer than zero.",
		},
	} {
		cfg := valid
		test.change(&cfg)

		_, err := control.New(&cfg, &session{Server: fakebmc.New(fakebmc.Config{}), closed: false}, logger{}, &recorder{})
		require.ErrorIs(t, err, control.ErrConfig, name)
		assert.Equal(t, test.want, refusal.Sentence(err), name)
	}
}

// TestOverrideFixed covers a fixed override: the speed replaces the curve's
// and is still kept within the hard limits. A fall waits for time to pass.
// The minimum holds a fixed speed below it.
func TestOverrideFixed(t *testing.T) {
	t.Parallel()

	controller, link, _ := newController(t, fakebmc.Config{}, false)
	expires := time.Now().Add(time.Hour)

	require.NoError(t, controller.SetOverride(&control.Override{
		Expires: expires, Actor: "admin", Kind: control.OverrideFixed, Percent: 30,
	}))

	sample := controller.Tick(t.Context())
	assert.Equal(t, control.ReasonOverride, sample.Decision.Reason)
	assert.Equal(t, uint8(30), sample.Command.Percent)
	require.NotNil(t, sample.Override)
	assert.Equal(t, "admin", sample.Override.Actor)
	assert.Equal(t, uint8(30), link.Fans().Speed)

	require.NoError(t, controller.SetOverride(&control.Override{
		Expires: expires, Actor: "admin", Kind: control.OverrideFixed, Percent: 0,
	}))

	sample = controller.Tick(t.Context())
	assert.Equal(t, uint8(30), sample.Command.Percent, "the fall limit allows no fall without time")

	fresh, _, _ := newController(t, fakebmc.Config{}, false)
	require.NoError(t, fresh.SetOverride(&control.Override{
		Expires: expires, Actor: "admin", Kind: control.OverrideFixed, Percent: 0,
	}))

	assert.Equal(t, uint8(10), fresh.Tick(t.Context()).Command.Percent, "the minimum holds")
}

// TestSetCurve covers replacing the curve while the controller runs. The
// next tick follows it. The fall limit still holds a fall back. A curve the
// policy cannot run is refused and changes nothing. Nil goes back to the
// template curve.
func TestSetCurve(t *testing.T) {
	t.Parallel()

	controller, link, _ := newController(t, fakebmc.Config{}, false)
	configured := controller.Curve()

	loud := curve.Curve{{Temp: 30, Percent: 60}, {Temp: 70, Percent: 60}}
	require.NoError(t, controller.SetCurve(loud))
	assert.Equal(t, loud, controller.Curve())

	loud[0].Percent = 99
	assert.InDelta(t, 60, controller.Curve()[0].Percent, 0, "the controller keeps its own copy")

	sample := controller.Tick(t.Context())
	assert.Equal(t, uint8(60), sample.Command.Percent)
	assert.Equal(t, uint8(60), link.Fans().Speed)

	require.NoError(t, controller.SetCurve(curve.Curve{{Temp: 30, Percent: 20}, {Temp: 70, Percent: 20}}))

	sample = controller.Tick(t.Context())
	assert.Equal(t, uint8(60), sample.Command.Percent, "the fall limit allows no fall without time")

	require.ErrorIs(t, controller.SetCurve(curve.Curve{{Temp: 80, Percent: 20}}), control.ErrCurve,
		"a curve that starts past the handoff temperature is refused")
	assert.InDelta(t, 20, controller.Curve()[0].Percent, 0)

	require.NoError(t, controller.SetCurve(nil))
	assert.Equal(t, configured, controller.Curve())
}

// TestOverrideAuto covers handing off by override. It also covers a fixed
// override never holding the fans down past a handoff limit.
func TestOverrideAuto(t *testing.T) {
	t.Parallel()

	controller, link, _ := newController(t, fakebmc.Config{}, false)
	expires := time.Now().Add(time.Hour)

	require.NoError(t, controller.SetOverride(&control.Override{
		Expires: expires, Actor: "admin", Kind: control.OverrideAuto, Percent: 0,
	}))

	sample := controller.Tick(t.Context())
	assert.Equal(t, control.ModeAuto, sample.Mode)
	assert.Equal(t, control.ReasonOverride, sample.Command.Reason)

	require.NoError(t, controller.SetOverride(&control.Override{
		Expires: expires, Actor: "admin", Kind: control.OverrideFixed, Percent: 10,
	}))
	link.SetReading(fakebmc.R730xdCPU1, 75, false)

	sample = controller.Tick(t.Context())
	assert.Equal(t, control.ReasonControlTemp, sample.Command.Reason)
	assert.False(t, link.Fans().Manual)
}

// TestOverrideOverruled covers when the fans follow an override as the
// temperature and the kind change. The maximum overrules a fixed speed until
// the CPU has cooled for a minute. A fixed speed that replaces a handoff waits
// just as long for the iDRAC to give the fans back.
func TestOverrideOverruled(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, link, _ := newController(t, fakebmc.Config{}, false)
		expires := time.Now().Add(time.Hour)

		for _, step := range []struct {
			name    string
			kind    control.OverrideKind
			mode    control.Mode
			cpu     uint8
			percent uint8
			decides bool
		}{
			{"cool", control.OverrideFixed, control.ModeManual, 40, 40, true},
			{"hot", control.OverrideFixed, control.ModeManual, 80, 100, false},
			{"held at the maximum", control.OverrideFixed, control.ModeManual, 40, 100, false},
			{"cool again", control.OverrideFixed, control.ModeManual, 40, 85, true},
			{"handed off", control.OverrideAuto, control.ModeAuto, 40, 0, true},
			{"held by the iDRAC", control.OverrideFixed, control.ModeAuto, 40, 0, false},
			{"taken back", control.OverrideFixed, control.ModeManual, 40, 40, true},
		} {
			require.NoError(t, controller.SetOverride(&control.Override{
				Expires: expires, Actor: "admin", Kind: step.kind, Percent: 40,
			}))
			link.SetReading(fakebmc.R730xdCPU1, step.cpu, false)

			sample := controller.Tick(t.Context())
			assert.Equal(t, step.mode, sample.Mode, step.name)
			assert.Equal(t, step.percent, sample.Percent, step.name)
			assert.Equal(t, step.decides, sample.Override.Decides(sample.Mode, sample.Command.Reason), step.name)

			time.Sleep(testLimits.HandoffHold / 2)
		}
	})
}

// TestOverrideExpires covers an override past its expiry: it is cleared and
// the policy decides again. The first tick that reads the sensors reports it
// once. One cleared before that tick is never reported.
func TestOverrideExpires(t *testing.T) {
	t.Parallel()

	controller, link, _ := newController(t, fakebmc.Config{}, false)
	past := &control.Override{
		Expires: time.Now().Add(-time.Second), Actor: "admin", Kind: control.OverrideFixed, Percent: 50,
	}

	require.NoError(t, controller.SetOverride(past))
	require.NotNil(t, controller.Override())

	link.Drop(1 << 20)
	assert.Nil(t, controller.Tick(t.Context()).Expired, "a failed read looks at no override")

	link.Drop(0)

	sample := controller.Tick(t.Context())
	assert.Nil(t, sample.Override)
	assert.Equal(t, past, sample.Expired)
	assert.Nil(t, controller.Override())
	assert.Nil(t, controller.Tick(t.Context()).Expired)

	require.NoError(t, controller.SetOverride(past))
	require.NoError(t, controller.SetOverride(nil))
	assert.Nil(t, controller.Tick(t.Context()).Expired, "it was cleared first")

	fresh, _, _ := newController(t, fakebmc.Config{}, false)
	require.NoError(t, fresh.SetOverride(past))
	assert.Equal(t, uint8(11), fresh.Tick(t.Context()).Command.Percent, "the policy decides again")
}

// TestOverrideValidate covers each override refused.
func TestOverrideValidate(t *testing.T) {
	t.Parallel()

	controller, _, _ := newController(t, fakebmc.Config{}, false)
	expires := time.Now().Add(time.Hour)

	for _, override := range []control.Override{
		{Expires: expires, Actor: "a", Kind: "loud", Percent: 0},
		{Expires: expires, Actor: "a", Kind: control.OverrideFixed, Percent: 101},
		{Expires: expires, Actor: "a", Kind: control.OverrideFixed, Percent: -1},
		{Expires: expires, Actor: "a", Kind: control.OverrideFixed, Percent: math.NaN()},
		{Expires: time.Time{}, Actor: "a", Kind: control.OverrideAuto, Percent: 0},
	} {
		require.ErrorIs(t, controller.SetOverride(&override), control.ErrOverride)
	}

	assert.Nil(t, controller.Override())
}

// debugLog keeps the debug records a controller writes.
type debugLog struct {
	logger

	// records are each record's message and arguments.
	records [][]any

	// mu guards records.
	mu sync.Mutex
}

// Debug keeps a record.
//
// Parameters:
//   - ctx: unused.
//   - msg: the message.
//   - args: key-value pairs.
func (l *debugLog) Debug(_ context.Context, msg string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.records = append(l.records, append([]any{msg}, args...))
}

// TestTickDebug covers the debug record each tick writes. It names each
// reading by sensor name and number. That way two CPUs called "Temp" stay
// apart.
// It shows the policy's percent beside the governed one.
func TestTickDebug(t *testing.T) {
	t.Parallel()

	policy, err := control.Template(control.TemplateLegacy)
	require.NoError(t, err)

	bmc := fakebmc.Config{Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading()}
	link := &session{Server: fakebmc.New(bmc), closed: false}
	log := &debugLog{logger: logger{}, records: nil, mu: sync.Mutex{}}

	controller, err := control.New(&control.Config{
		Name: "r730xd", Sensors: control.DefaultSensors(), Policy: policy, Limits: testLimits,
		Interval: 10 * time.Second, Passive: true,
	}, link, log, &recorder{samples: nil, mu: sync.Mutex{}, panicAt: 0})
	require.NoError(t, err)

	controller.Tick(t.Context())

	require.Len(t, log.records, 1)

	record := log.records[0]
	require.Equal(t, "Tick", record[0])

	fields := map[string]any{}
	for i := 1; i+1 < len(record); i += 2 {
		key, ok := record[i].(string)
		require.True(t, ok)

		fields[key] = record[i+1]
	}

	temps, ok := fields["temps"].(map[string]float64)
	require.True(t, ok)
	assert.Len(t, temps, 4)
	assert.InDelta(t, 22, temps["Inlet Temp #"+strconv.Itoa(int(fakebmc.R730xdInlet))], 0)
	assert.InDelta(t, 40, temps["Temp #"+strconv.Itoa(int(fakebmc.R730xdCPU1))], 0)
	assert.InDelta(t, 42, temps["Temp #"+strconv.Itoa(int(fakebmc.R730xdCPU2))], 0)
	assert.Equal(t, "r730xd", fields["server"])
	assert.Equal(t, true, fields["passive"])
	assert.Equal(t, false, fields["sent"])
	assert.Equal(t, uint8(11), fields["percent"])
	assert.Equal(t, uint16(112), fields["watts"])
	assert.NotContains(t, fields, "error")
}

// TestRunReleaseFails covers a BMC that stops answering before gpsu stops.
// The handoff fails. The controller keeps the failure for whoever reports
// it.
func TestRunReleaseFails(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, link, _ := newController(t, fakebmc.Config{}, false)

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})

		go func() {
			defer close(done)

			controller.Run(ctx)
		}()

		synctest.Wait()
		require.NoError(t, controller.ReleaseErr())

		link.Drop(1 << 20)
		cancel()
		<-done

		require.ErrorIs(t, controller.ReleaseErr(), fakebmc.ErrDropped)
		assert.True(t, link.Fans().Manual, "the fans stay where they were")
	})
}

// TestRunReleaseAfterHandoff covers a BMC that stops answering once the iDRAC
// has the fans. The handoff on stop fails. The controller says whether it set a
// speed since the iDRAC took the fans. One that the BMC didn't confirm counts. One that the
// BMC rejected doesn't.
func TestRunReleaseAfterHandoff(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		handedOff, retaken, rejected bool
	}{
		"never reached": {}, "handed off": {handedOff: true},
		"taken again": {handedOff: true, retaken: true},
		"rejected":    {handedOff: true, retaken: true, rejected: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				guid := ipmi.GUID{1}
				controller, link, _ := newController(t, fakebmc.Config{GUID: guid}, false)

				if test.handedOff {
					require.NoError(t, controller.Tick(t.Context()).SendErr)

					sentTo, sent := controller.SentSpeed()
					require.True(t, sent)
					require.Equal(t, guid, sentTo)
					require.NoError(t, controller.SetOverride(&control.Override{
						Expires: time.Now().Add(time.Hour), Actor: "admin", Kind: control.OverrideAuto, Percent: 0,
					}))
					require.NoError(t, controller.Tick(t.Context()).SendErr)
				}

				if test.retaken {
					time.Sleep(testLimits.HandoffHold)

					link.refuse, link.silent = test.rejected, !test.rejected

					require.NoError(t, controller.SetOverride(nil))
					require.Error(t, controller.Tick(t.Context()).SendErr)
				}

				link.Drop(1 << 20)

				link.refuse, link.silent = false, false
				stopped, cancel := context.WithCancel(t.Context())
				cancel()
				controller.Run(stopped)

				require.ErrorIs(t, controller.ReleaseErr(), fakebmc.ErrDropped)
				assert.Zero(t, controller.Commanded(), "no iDRAC answered the last command")

				sentTo, sent := controller.SentSpeed()
				assert.Equal(t, test.retaken && !test.rejected, sent)
				assert.Equal(t, sent, sentTo == guid)
				assert.True(t, link.closed)
			})
		})
	}
}

// TestCommandRecipient covers a session that reaches another iDRAC right after the first
// one answered a request. The first one's answer stays its own. A speed that then goes to
// the other one leaves the first one with its fans taken. The controller therefore lost
// it. The other one has the speed unless it rejects it.
func TestCommandRecipient(t *testing.T) {
	t.Parallel()

	first, second := ipmi.GUID{1}, ipmi.GUID{2}

	for name, test := range map[string]struct {
		answers                  ipmi.GUID
		handsOff, rejects, drops bool
		lost, sent               bool
	}{
		"handoff":                 {handsOff: true, answers: first},
		"speed":                   {answers: second, lost: true, sent: true},
		"speed that is rejected":  {rejects: true, answers: second, lost: true},
		"speed without an answer": {drops: true, answers: first, lost: true, sent: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				controller, link, _ := newController(t, fakebmc.Config{GUID: first}, false)

				other := fakebmc.New(fakebmc.Config{
					Sensors: fakebmc.R730xdSensors(), GUID: second, RejectDellCommands: test.rejects,
				})
				if test.drops {
					other.Drop(1)
				}

				link.answered = func() { link.Server = other }

				if test.handsOff {
					require.NoError(t, controller.Release(t.Context()))
				} else {
					sample := controller.Tick(t.Context())
					require.Equal(t, test.rejects || test.drops, sample.SendErr != nil)
				}

				assert.Equal(t, test.answers, controller.Commanded())

				lostGUID, lost := controller.SpeedLost()
				assert.Equal(t, test.lost, lost)
				assert.Equal(t, test.lost, lostGUID == first)

				sentTo, sent := controller.SentSpeed()
				assert.Equal(t, test.sent, sent)
				assert.Equal(t, test.sent, sentTo == second)
			})
		})
	}
}

// TestSpeedLostLater covers an iDRAC that sends no GUID at one login. The controller keeps
// the GUID it knew. It therefore still notices another iDRAC after that.
func TestSpeedLostLater(t *testing.T) {
	t.Parallel()

	first, second := ipmi.GUID{1}, ipmi.GUID{2}

	for name, unknown := range map[string]ipmi.GUID{
		"zeros": {}, "a run of FFh": ipmi.GUID(bytes.Repeat([]byte{0xFF}, len(first))),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				controller, link, _ := newController(t, fakebmc.Config{GUID: first}, false)

				for _, guid := range []ipmi.GUID{first, unknown, second} {
					_, lost := controller.SpeedLost()
					require.False(t, lost)

					link.Server = fakebmc.New(fakebmc.Config{
						Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading(), GUID: guid,
					})

					require.True(t, controller.Tick(t.Context()).Sent)
					time.Sleep(testLimits.ReassertEvery)
				}

				lostGUID, lost := controller.SpeedLost()
				assert.True(t, lost)
				assert.Equal(t, first, lostGUID)
			})
		})
	}
}

// TestSpeedLost covers another iDRAC that answers while the first one still has the
// controller's speed. The controller says so once, whatever it sends the new one. It
// says nothing once the first one took its fans back or when a GUID is missing.
func TestSpeedLost(t *testing.T) {
	t.Parallel()

	first, second := ipmi.GUID{8: 0x80}, ipmi.GUID{8: 0x81}

	for name, test := range map[string]struct {
		guid                       ipmi.GUID
		handedOff, rejected, stops bool
		lost                       bool
	}{
		"speed":                {guid: second, lost: true},
		"rejected":             {guid: second, rejected: true, lost: true},
		"stops":                {guid: second, stops: true, lost: true},
		"handed off before":    {guid: second, handedOff: true},
		"the same":             {guid: first},
		"the new one has none": {guid: ipmi.GUID{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				controller, link, _ := newController(t, fakebmc.Config{GUID: first}, false)

				require.NoError(t, controller.Tick(t.Context()).SendErr)

				_, lost := controller.SpeedLost()
				require.False(t, lost)

				if test.handedOff {
					require.NoError(t, controller.Release(t.Context()))
				}

				link.Server = fakebmc.New(fakebmc.Config{
					Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading(), GUID: test.guid,
				})
				link.refuse = test.rejected

				time.Sleep(testLimits.ReassertEvery)

				if test.stops {
					stopped, cancel := context.WithCancel(t.Context())
					cancel()
					controller.Run(stopped)
				} else {
					controller.Tick(t.Context())
				}

				lostGUID, lost := controller.SpeedLost()
				assert.Equal(t, test.lost, lost)
				assert.Equal(t, test.lost, lostGUID == first)
				assert.Equal(t, test.guid, controller.Commanded())

				_, lost = controller.SpeedLost()
				assert.False(t, lost, "it says so once")

				sentTo, sent := controller.SentSpeed()
				assert.Equal(t, !test.rejected && !test.stops, sent)

				if sent {
					assert.Equal(t, cmp.Or(test.guid, first), sentTo)
				}
			})
		})
	}
}

// TestRelease covers handing the fans back again after a try that failed. Each
// try closes the session, even once its context has ended.
func TestRelease(t *testing.T) {
	t.Parallel()

	controller, link, _ := newController(t, fakebmc.Config{}, false)
	controller.Tick(t.Context())
	require.True(t, link.Fans().Manual)

	ended, cancel := context.WithCancel(t.Context())
	cancel()

	link.Drop(1)
	require.ErrorIs(t, controller.Release(ended), fakebmc.ErrDropped)
	assert.True(t, link.closed)
	assert.True(t, link.Fans().Manual)

	link.closed = false
	require.NoError(t, controller.Release(t.Context()))
	assert.True(t, link.closed)
	assert.False(t, link.Fans().Manual)
}

// levelLog keeps the messages of information and warning records.
type levelLog struct {
	logger

	// infos are the information messages.
	infos []string

	// warnings are the warning messages.
	warnings []string

	// mu guards infos and warnings.
	mu sync.Mutex
}

// Info keeps an information message.
//
// Parameters:
//   - ctx: unused.
//   - msg: the message.
//   - args: unused.
func (l *levelLog) Info(_ context.Context, msg string, _ ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.infos = append(l.infos, msg)
}

// Warn keeps a warning message.
//
// Parameters:
//   - ctx: unused.
//   - msg: the message.
//   - args: unused.
func (l *levelLog) Warn(_ context.Context, msg string, _ ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.warnings = append(l.warnings, msg)
}

// newLoggedController builds a passive controller for an R730xd-like
// fake BMC that logs to a [levelLog].
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *control.Controller: the controller.
//   - *session: its session.
//   - *levelLog: its log.
func newLoggedController(t *testing.T) (*control.Controller, *session, *levelLog) {
	t.Helper()

	policy, err := control.Template(control.TemplateLegacy)
	require.NoError(t, err)

	bmc := fakebmc.Config{Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading()}
	link := &session{Server: fakebmc.New(bmc), closed: false}
	log := &levelLog{logger: logger{}, infos: nil, warnings: nil, mu: sync.Mutex{}}

	controller, err := control.New(&control.Config{
		Name: "r730xd", Sensors: control.DefaultSensors(), Policy: policy, Limits: testLimits,
		Interval: 10 * time.Second, Passive: true,
	}, link, log, &recorder{samples: nil, mu: sync.Mutex{}, panicAt: 0})
	require.NoError(t, err)

	return controller, link, log
}

// TestCPUBlipReadsAgain covers an iDRAC that flags both CPU readings
// unavailable for a moment. The tick reads them again half a second later.
// It keeps control and does not hand off. Each miss is logged with the
// BMC's status bits.
func TestCPUBlipReadsAgain(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, link, log := newLoggedController(t)
		controller.Tick(t.Context())

		// The first tick takes control. That message is not a miss.
		log.infos = nil

		link.Blip(fakebmc.R730xdCPU1, 1)
		link.Blip(fakebmc.R730xdCPU2, 1)

		sample := controller.Tick(t.Context())
		require.NoError(t, sample.ReadErr)
		assert.Equal(t, []float64{40, 42}, sample.Readings.CPUs)
		assert.Equal(t, control.ModeManual, sample.Command.Mode)
		assert.Empty(t, sample.Command.Reason)
		assert.GreaterOrEqual(t, sample.ReadDuration, 500*time.Millisecond, "the tick waited before reading again")
		assert.Equal(t, []control.Miss{
			{Name: "Temp", Number: fakebmc.R730xdCPU1, Scanning: true, Unavailable: true, Recovered: true},
			{Name: "Temp", Number: fakebmc.R730xdCPU2, Scanning: true, Unavailable: true, Recovered: true},
		}, sample.Misses)
		assert.Equal(t, []string{"Temperature read again after a miss", "Temperature read again after a miss"}, log.infos)
		assert.Empty(t, log.warnings)
	})
}

// TestCPUOutageHandsOff covers CPU readings that stay unavailable on the
// second read. For up to 15 s the last speed holds, and the gap is logged
// once. A longer outage hands control to the iDRAC. Each miss is a warning.
func TestCPUOutageHandsOff(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, link, log := newLoggedController(t)
		first := controller.Tick(t.Context())

		log.infos = nil

		link.Blip(fakebmc.R730xdCPU1, 4)
		link.Blip(fakebmc.R730xdCPU2, 4)

		time.Sleep(10 * time.Second)

		held := controller.Tick(t.Context())
		require.NoError(t, held.ReadErr)
		assert.Empty(t, held.Readings.CPUs)
		assert.Equal(t, control.ModeManual, held.Command.Mode, "the last speed holds")
		assert.Equal(t, first.Command.Percent, held.Command.Percent)
		assert.Equal(t, []string{"CPU readings missing. The last fan speed holds"}, log.infos)
		require.Len(t, held.Misses, 2)
		assert.False(t, held.Misses[0].Recovered)

		time.Sleep(10 * time.Second)

		sample := controller.Tick(t.Context())
		require.NoError(t, sample.ReadErr)
		assert.Empty(t, sample.Readings.CPUs)
		assert.Equal(t, control.ReasonNoCPU, sample.Command.Reason, "20 s is past the grace")
		assert.Equal(t, control.ModeAuto, sample.Command.Mode)
		assert.Len(t, log.warnings, 4)
	})
}

// TestCPUNotConverted covers CPU sensors that read 1/x and report zero. The BMC
// calls the readings valid, but neither is a number. No earlier temperature
// stands in for them. The last speed holds for up to 15 s before control goes
// to the iDRAC.
func TestCPUNotConverted(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		sensors := fakebmc.R730xdSensors()
		for i := range sensors {
			if sensors[i].Record.Entity == sdr.EntityProcessor {
				// 1 / (25 * 10^-3) is 40 degrees.
				sensors[i].Record.Factors.Linearization = sdr.LinearInverse
				sensors[i].Record.Factors.RExp, sensors[i].Raw = -3, 25
			}
		}

		controller, link, _ := newController(t, fakebmc.Config{Sensors: sensors}, false)

		first := controller.Tick(t.Context())
		assert.InDeltaSlice(t, []float64{40, 40}, first.Readings.CPUs, 1e-9)
		assert.Equal(t, control.ModeManual, first.Command.Mode)

		link.SetReading(fakebmc.R730xdCPU1, 0, false)
		link.SetReading(fakebmc.R730xdCPU2, 0, false)

		time.Sleep(10 * time.Second)

		held := controller.Tick(t.Context())
		require.NoError(t, held.ReadErr)
		assert.Empty(t, held.Readings.CPUs)
		require.Len(t, held.Misses, 2)
		assert.False(t, held.Misses[0].Unavailable, "the BMC calls the reading valid")
		assert.Equal(t, control.ModeManual, held.Command.Mode)
		assert.Equal(t, first.Command.Percent, held.Command.Percent)

		time.Sleep(10 * time.Second)

		sample := controller.Tick(t.Context())
		assert.Equal(t, control.ReasonNoCPU, sample.Command.Reason)
		assert.Equal(t, control.ModeAuto, sample.Command.Mode)
		assert.False(t, link.Fans().Manual)
	})
}

// TestReadFailureLogged covers sensors that fail to read. The first failure
// of several in a row is a warning. The next outage is one again.
func TestReadFailureLogged(t *testing.T) {
	t.Parallel()

	controller, link, log := newLoggedController(t)

	link.Drop(1 << 20)
	controller.Tick(t.Context())
	controller.Tick(t.Context())
	assert.Equal(t, []string{"Reading the sensors failed"}, log.warnings)

	link.Drop(0)
	controller.Tick(t.Context())
	assert.Len(t, log.warnings, 1)

	link.Drop(1 << 20)
	controller.Tick(t.Context())
	assert.Len(t, log.warnings, 2)
}

// TestSampleInEffect covers whether the fans are under a tick's command. A
// handoff the BMC never got isn't in effect. The fans keep their speed. One
// that took effect stays in effect while the BMC doesn't answer.
func TestSampleInEffect(t *testing.T) {
	t.Parallel()

	controller, link, _ := newController(t, fakebmc.Config{}, false)

	first := controller.Tick(t.Context())
	assert.True(t, first.InEffect())
	assert.Equal(t, first.Command.Percent, first.Percent)
	assert.NotZero(t, first.Percent)

	link.Drop(1 << 20)

	unsent := controller.Tick(t.Context())
	require.Error(t, unsent.SendErr)
	assert.Equal(t, control.ModeAuto, unsent.Command.Mode)
	assert.False(t, unsent.InEffect())
	assert.True(t, unsent.Unsettled)

	percent, manual := unsent.ManualPercent()
	assert.True(t, manual, "gpsu still controls the fans")
	assert.Equal(t, first.Percent, percent)

	link.Drop(1)

	handed := controller.Tick(t.Context())
	require.Error(t, handed.ReadErr)
	assert.True(t, handed.InEffect())
	assert.False(t, handed.Unsettled)

	_, manual = handed.ManualPercent()
	assert.False(t, manual, "the iDRAC sets the speed")

	link.Drop(1 << 20)

	repeated := controller.Tick(t.Context())
	require.Error(t, repeated.ReadErr)
	assert.True(t, repeated.InEffect())
}

// TestReadAgainStops covers a tick whose deadline ends while it waits to
// read again. The read fails with the deadline's error.
func TestReadAgainStops(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, link, _ := newLoggedController(t)
		controller.Tick(t.Context())

		link.Blip(fakebmc.R730xdCPU1, 1)

		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()

		sample := controller.Tick(ctx)
		require.ErrorIs(t, sample.ReadErr, context.DeadlineExceeded)
	})
}

// warnings counts the warnings a controller logs about the PCIe cooling
// response.
type warnings struct {
	// mu guards count.
	mu sync.Mutex

	// count is how many such warnings were logged.
	count int
}

// Debug discards a message.
func (*warnings) Debug(context.Context, string, ...any) {}

// Info discards a message.
func (*warnings) Info(context.Context, string, ...any) {}

// Warn counts a warning about the PCIe cooling response.
func (w *warnings) Warn(_ context.Context, msg string, _ ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if strings.Contains(msg, "PCIe") {
		w.count++
	}
}

// newCooling builds a controller that sets the PCIe cooling response.
//
// Parameters:
//   - t: the test.
//   - bmc: the fake BMC's settings.
//   - cooling: what to do with the PCIe cooling response.
//   - passive: whether to run in passive mode.
//
// Returns:
//   - *control.Controller: the controller.
//   - *session: its session.
//   - *warnings: its warnings.
func newCooling(
	t *testing.T, bmc fakebmc.Config, cooling control.PCIeCooling, passive bool,
) (*control.Controller, *session, *warnings) {
	t.Helper()

	bmc.Sensors, bmc.Power = fakebmc.R730xdSensors(), fakebmc.R730xdPowerReading()

	policy, err := control.Template(control.TemplateLegacy)
	require.NoError(t, err)

	link := &session{Server: fakebmc.New(bmc), closed: false}
	logged := &warnings{mu: sync.Mutex{}, count: 0}

	controller, err := control.New(&control.Config{
		Name: "r730xd", Sensors: control.DefaultSensors(), Policy: policy, Limits: testLimits,
		Interval: 10 * time.Second, Passive: passive, PCIeCooling: cooling,
	}, link, logged, &recorder{samples: nil, mu: sync.Mutex{}, panicAt: 0})
	require.NoError(t, err)

	return controller, link, logged
}

// TestPCIeCooling covers the PCIe cooling response. A controller sets it as
// configured on its first tick. Leaving it alone or passive mode never touches
// it. A refusal is logged once and tried again on each tick.
func TestPCIeCooling(t *testing.T) {
	t.Parallel()

	controller, link, _ := newCooling(t, fakebmc.Config{}, control.PCIeDisabled, false)
	controller.Tick(t.Context())
	assert.False(t, link.Fans().PCIeCooling)

	for _, test := range []struct {
		name    string
		cooling control.PCIeCooling
		passive bool
	}{
		{name: "unchanged", cooling: control.PCIeUnchanged, passive: false},
		{name: "passive", cooling: control.PCIeDisabled, passive: true},
		{name: "already on", cooling: control.PCIeEnabled, passive: false},
	} {
		controller, link, _ = newCooling(t, fakebmc.Config{}, test.cooling, test.passive)
		controller.Tick(t.Context())
		assert.True(t, link.Fans().PCIeCooling, test.name)
	}

	controller, link, logged := newCooling(t, fakebmc.Config{RejectDellCommands: true}, control.PCIeDisabled, false)
	controller.Tick(t.Context())
	controller.Tick(t.Context())
	assert.True(t, link.Fans().PCIeCooling)

	logged.mu.Lock()
	defer logged.mu.Unlock()

	assert.Equal(t, 1, logged.count, "only the first refusal is logged")
}

// TestPCIeCoolingAfterSpeed covers a BMC that leaves requests about the PCIe cooling
// response without an answer. After a failed fan command, the tick sends none of them.
// The next fan command goes out before them.
func TestPCIeCoolingAfterSpeed(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, link, _ := newCooling(t, fakebmc.Config{}, control.PCIeDisabled, false)

		link.silent, link.coolingless = true, true

		sample := controller.Tick(t.Context())
		require.NoError(t, sample.ReadErr)
		require.True(t, sample.Unsettled)
		assert.Zero(t, link.coolings)

		link.silent = false

		start := time.Now()

		var waited []time.Duration

		link.answered = func() { waited = append(waited, time.Since(start)) }

		sample = controller.Tick(t.Context())
		require.NoError(t, sample.SendErr)
		assert.Equal(t, []time.Duration{0, 0}, waited)
		assert.Equal(t, 1, link.coolings)
		assert.Equal(t, 6*time.Second, time.Since(start))
	})
}
