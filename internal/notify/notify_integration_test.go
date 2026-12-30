// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify_test

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/notify"
)

// setSpeed is the first data byte of Dell's command that sets the fan speed.
const setSpeed = 0x02

// session adapts an in-process fake BMC to [control.Session]. Its reads and
// its fan commands can fail apart.
type session struct {
	*fakebmc.Server

	// unread fails each request that isn't a fan command.
	unread bool

	// deaf fails each fan command.
	deaf bool

	// mute loses the answer to each fan command. The BMC still carries it out.
	mute bool

	// speedless fails each command that sets a speed. The BMC still takes the
	// one before it that turns the iDRAC's own control off.
	speedless bool
}

// Close does nothing.
//
// Parameters:
//   - ctx: unused.
//
// Returns:
//   - error: always nil.
func (*session) Close(context.Context) error { return nil }

// Send answers a request, or fails it as a BMC that doesn't answer does.
//
// Parameters:
//   - ctx: cancellation.
//   - request: the request.
//
// Returns:
//   - ipmi.Response: the BMC's response.
//   - error: the BMC's error, or [lanplus.ErrTimeout].
func (s *session) Send(ctx context.Context, request ipmi.Request) (ipmi.Response, error) {
	fans := request.NetFn == ipmi.NetFnOEM
	speed := fans && bytes.HasPrefix(request.Data, []byte{setSpeed})

	if (fans && s.deaf) || (speed && s.speedless) || (!fans && s.unread) {
		return ipmi.Response{}, fmt.Errorf("command 0x%02x: %w", request.Command, lanplus.ErrTimeout)
	}

	response, err := s.Server.Send(ctx, request)
	if err != nil {
		return response, fmt.Errorf("fake BMC: %w", err)
	}

	if fans && s.mute {
		return ipmi.Response{}, fmt.Errorf("command 0x%02x: %w", request.Command, lanplus.ErrTimeout)
	}

	return response, nil
}

// discard drops a controller's log messages.
type discard struct{}

// Debug drops a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (discard) Debug(context.Context, string, ...any) {}

// Info drops a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (discard) Info(context.Context, string, ...any) {}

// Warn drops a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (discard) Warn(context.Context, string, ...any) {}

// titles keeps the titles of the events a watch sends.
type titles []string

// Notify keeps an event's title.
//
// Parameters:
//   - event: the event.
func (t *titles) Notify(event notify.Event) {
	*t = append(*t, event.Severity.String()+": "+event.Title)
}

// controlled returns a controller for an R730xd-like fake BMC. A watch is
// its recorder.
//
// Parameters:
//   - t: the test.
//   - maximum: the highest fan speed. Below 100%, a temperature that keeps
//     rising hands off after a minute.
//
// Returns:
//   - *control.Controller: the controller.
//   - *session: its session with the BMC.
//   - *titles: what the watch sent.
func controlled(t *testing.T, maximum float64) (*control.Controller, *session, *titles) {
	t.Helper()

	policy, err := control.Template(control.TemplateLegacy)
	require.NoError(t, err)

	bmc := &session{
		Server: fakebmc.New(fakebmc.Config{Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading()}),
		unread: false, deaf: false, mute: false, speedless: false,
	}
	sent := &titles{}

	controller, err := control.New(&control.Config{
		Name: "r730xd", Sensors: control.DefaultSensors(), Policy: policy, Interval: 10 * time.Second,
		Limits: control.Limits{
			ReassertEvery: time.Minute, HandoffHold: 2 * time.Minute, HandoffAfter: time.Minute, MinPercent: 10,
			MaxPercent: maximum, MaxFallPerMinute: 30, ReturnMargin: 3,
		},
		Passive: false,
	}, bmc, discard{}, notify.NewWatch(sent, func(string) string { return "" }))
	require.NoError(t, err)

	return controller, bmc, sent
}

// tick runs ticks ten seconds apart.
//
// Parameters:
//   - ctx: cancellation.
//   - controller: the controller.
//   - n: how many ticks.
func tick(ctx context.Context, controller *control.Controller, n int) {
	for range n {
		controller.Tick(ctx)
		time.Sleep(10 * time.Second)
	}
}

// TestWatchOutage covers a BMC that stops answering. It uses the real
// controller. Its reads fail. The handoff fails too. The fans therefore stay
// at the last speed set. That is critical. When the BMC answers again, the
// governor holds the iDRAC in control for a while. That hold is part of the
// outage. No handoff is reported for it.
func TestWatchOutage(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, bmc, sent := controlled(t, 100)

		tick(t.Context(), controller, 1)
		bmc.unread, bmc.deaf = true, true
		tick(t.Context(), controller, 3)
		bmc.unread, bmc.deaf = false, false
		tick(t.Context(), controller, 30)

		assert.Equal(t, titles{"critical: r730xd's fans are stuck at 11%", "info: gpsu can read r730xd again"}, *sent)
	})
}

// TestWatchOutageHandsOffLater covers an outage whose handoff works only
// after a while. It uses the real controller. The handoff is reported while
// the sensors still fail to read.
func TestWatchOutageHandsOffLater(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, bmc, sent := controlled(t, 100)

		tick(t.Context(), controller, 1)
		bmc.unread, bmc.deaf = true, true
		tick(t.Context(), controller, 9)
		bmc.deaf = false
		tick(t.Context(), controller, 6)
		assert.Equal(t, control.ModeAuto, controller.Tick(t.Context()).Mode)
		assert.False(t, bmc.Fans().Manual, "the iDRAC runs the fans")
		bmc.unread = false
		tick(t.Context(), controller, 30)

		assert.Equal(t, titles{
			"critical: r730xd's fans are stuck at 11%", "warning: r730xd handed off to the iDRAC",
			"info: gpsu can read r730xd again",
		}, *sent)
	})
}

// TestWatchOutageHandsOffFirst covers an outage whose first handoff works. It
// uses the real controller. The commands that then fail only repeat it. The
// iDRAC runs the fans all along. Nothing is critical.
func TestWatchOutageHandsOffFirst(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, bmc, sent := controlled(t, 100)

		tick(t.Context(), controller, 1)

		bmc.unread = true
		tick(t.Context(), controller, 12)

		bmc.deaf = true
		tick(t.Context(), controller, 20)

		bmc.unread, bmc.deaf = false, false
		tick(t.Context(), controller, 30)

		assert.Equal(t, titles{"warning: gpsu can't read r730xd", "info: gpsu can read r730xd again"}, *sent)
	})
}

// TestWatchHalfTaken covers fans that gpsu takes from the iDRAC without
// setting their speed. It uses the real controller. The sensors then fail
// too. No notice may say that the iDRAC runs the fans until it does.
func TestWatchHalfTaken(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, bmc, sent := controlled(t, 100)

		require.NoError(t, controller.SetOverride(&control.Override{
			Expires: time.Now().Add(15 * time.Second), Actor: "", Kind: control.OverrideAuto, Percent: 0,
		}))
		tick(t.Context(), controller, 1)
		assert.False(t, bmc.Fans().Manual)

		bmc.speedless = true

		tick(t.Context(), controller, 20)
		assert.True(t, bmc.Fans().Manual, "the iDRAC took only the first command")

		*sent = nil
		bmc.unread, bmc.deaf = true, true

		tick(t.Context(), controller, 3)
		assert.Equal(t, titles{"critical: gpsu can't control r730xd's fans"}, *sent)

		bmc.deaf = false

		tick(t.Context(), controller, 1)
		assert.False(t, bmc.Fans().Manual, "the handoff is sent again at once")
		assert.Equal(t, "warning: r730xd handed off to the iDRAC", (*sent)[len(*sent)-1])
	})
}

// TestWatchTemperature covers a hot CPU. It uses the real controller. The
// fans at their maximum are critical. The return to the curve follows once
// the CPU cools and the hold passes.
func TestWatchTemperature(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, bmc, sent := controlled(t, 100)

		tick(t.Context(), controller, 1)
		bmc.SetReading(fakebmc.R730xdCPU1, 95, false)
		bmc.SetReading(fakebmc.R730xdCPU2, 95, false)
		tick(t.Context(), controller, 3)
		assert.EqualValues(t, 100, bmc.Fans().Speed)
		bmc.SetReading(fakebmc.R730xdCPU1, 40, false)
		bmc.SetReading(fakebmc.R730xdCPU2, 42, false)
		tick(t.Context(), controller, 30)

		assert.Equal(t, titles{"critical: r730xd is too hot", "info: r730xd is back on its curve"}, *sent)
	})
}

// TestWatchTemperatureStuck covers a hot CPU while the BMC ignores each fan
// command. It uses the real controller. The alert must not claim the maximum
// speed. The fans still run at the curve's.
func TestWatchTemperatureStuck(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, bmc, sent := controlled(t, 100)

		tick(t.Context(), controller, 1)

		bmc.deaf = true
		bmc.SetReading(fakebmc.R730xdCPU1, 95, false)
		bmc.SetReading(fakebmc.R730xdCPU2, 95, false)
		tick(t.Context(), controller, 6)
		assert.EqualValues(t, 11, bmc.Fans().Speed)

		bmc.deaf = false
		tick(t.Context(), controller, 2)
		assert.EqualValues(t, 100, bmc.Fans().Speed)

		assert.Equal(t, titles{
			"critical: r730xd is too hot and its fans are stuck at 11%", "warning: r730xd's fans are no longer stuck",
		}, *sent)
	})
}

// TestWatchHandoffFailsHot covers a CPU that keeps getting hotter with the
// fans at their maximum of 80% while the BMC ignores each fan command. It
// uses the real controller. After a handoff that fails, the governor asks for
// the maximum again. The fans already run at it. They still count as stuck.
// The handoff that works later is reported.
func TestWatchHandoffFailsHot(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, bmc, sent := controlled(t, 80)

		// heat sets both CPUs' temperature.
		heat := func(temp uint8) {
			bmc.SetReading(fakebmc.R730xdCPU1, temp, false)
			bmc.SetReading(fakebmc.R730xdCPU2, temp, false)
		}

		tick(t.Context(), controller, 1)
		heat(85)
		tick(t.Context(), controller, 5)

		bmc.deaf = true

		heat(90)
		tick(t.Context(), controller, 15)
		heat(95)
		tick(t.Context(), controller, 8)

		assert.Equal(t, titles{
			"critical: r730xd is too hot", "critical: r730xd is too hot and its fans are stuck at 80%",
		}, *sent)

		bmc.deaf = false

		heat(99)
		tick(t.Context(), controller, 20)
		assert.False(t, bmc.Fans().Manual, "the iDRAC runs the fans")
		assert.Equal(t, "warning: r730xd handed off to the iDRAC", (*sent)[len(*sent)-1])
	})
}

// TestWatchLostAnswer covers a handoff the BMC carries out without answering
// while a CPU keeps getting hotter. It uses the real controller. The CPU then
// cools to where the maximum began, so the governor asks for the maximum
// again. That speed is the last one confirmed, but the iDRAC has the fans. The
// fans still count as stuck. The command goes out at once.
func TestWatchLostAnswer(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, bmc, sent := controlled(t, 80)

		// heat sets both CPUs' temperature.
		heat := func(temp uint8) {
			bmc.SetReading(fakebmc.R730xdCPU1, temp, false)
			bmc.SetReading(fakebmc.R730xdCPU2, temp, false)
		}

		tick(t.Context(), controller, 1)
		heat(85)

		// The maximum is sent again after a minute. The handoff below comes
		// 30 seconds later. The next repeat isn't due for a while then.
		tick(t.Context(), controller, 9)
		heat(90)

		bmc.mute = true

		tick(t.Context(), controller, 1)
		assert.False(t, bmc.Fans().Manual, "the BMC carried out the handoff")
		assert.Equal(t, titles{
			"critical: r730xd is too hot", "critical: r730xd is too hot and its fans are stuck at 80%",
		}, *sent)

		bmc.mute = false

		heat(85)
		tick(t.Context(), controller, 1)
		assert.True(t, bmc.Fans().Manual, "the maximum is sent at once")
		assert.EqualValues(t, 80, bmc.Fans().Speed)
		assert.Equal(t, "warning: r730xd's fans are no longer stuck", (*sent)[len(*sent)-1])
	})
}
