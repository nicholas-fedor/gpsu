// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/notify"
)

// session adapts an in-process fake BMC to [control.Session].
type session struct {
	*fakebmc.Server
}

// Close does nothing.
//
// Parameters:
//   - ctx: unused.
//
// Returns:
//   - error: always nil.
func (session) Close(context.Context) error { return nil }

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
//
// Returns:
//   - *control.Controller: the controller.
//   - *fakebmc.Server: its BMC.
//   - *titles: what the watch sent.
func controlled(t *testing.T) (*control.Controller, *fakebmc.Server, *titles) {
	t.Helper()

	policy, err := control.Template(control.TemplateLegacy)
	require.NoError(t, err)

	bmc := fakebmc.New(fakebmc.Config{Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading()})
	sent := &titles{}

	controller, err := control.New(&control.Config{
		Name: "r730xd", Sensors: control.DefaultSensors(), Policy: policy, Interval: 10 * time.Second,
		Limits: control.Limits{
			ReassertEvery: time.Minute, HandoffHold: 2 * time.Minute, MinPercent: 10, MaxPercent: 100,
			MaxFallPerMinute: 30, ReturnMargin: 3,
		},
		Passive: false,
	}, session{Server: bmc}, discard{}, notify.NewWatch(sent, func(string) string { return "" }))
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
// controller. Its reads fail. The handback fails too. The fans therefore
// stay at the last speed set. That is critical. When the BMC answers again,
// the governor holds the iDRAC in control for a while. That hold is part of
// the outage. No handoff is reported for it.
func TestWatchOutage(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, bmc, sent := controlled(t)

		tick(t.Context(), controller, 1)
		bmc.Drop(1 << 20)
		tick(t.Context(), controller, 3)
		bmc.Drop(0)
		tick(t.Context(), controller, 30)

		assert.Equal(t, titles{
			"critical: r730xd cannot be read or handed back to the iDRAC",
			"info: r730xd's sensors read again",
		}, *sent)
	})
}

// TestWatchTemperature covers a hot CPU. It uses the real controller. The
// fans at their maximum are critical. The return to the curve follows once
// the CPU cools and the hold passes.
func TestWatchTemperature(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		controller, bmc, sent := controlled(t)

		tick(t.Context(), controller, 1)
		bmc.SetReading(fakebmc.R730xdCPU1, 95, false)
		bmc.SetReading(fakebmc.R730xdCPU2, 95, false)
		tick(t.Context(), controller, 3)
		bmc.SetReading(fakebmc.R730xdCPU1, 40, false)
		bmc.SetReading(fakebmc.R730xdCPU2, 42, false)
		tick(t.Context(), controller, 30)

		assert.Equal(t, titles{
			"critical: r730xd runs its fans at the maximum speed",
			"info: r730xd is back on its curve",
		}, *sent)
	})
}
