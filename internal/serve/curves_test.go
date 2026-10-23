// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/fleet"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/status"
)

// TestCurveTargets covers running a curve on a server's controller. The
// controller takes a curve its policy can run and refuses one it cannot. A
// server without a controller is unknown.
func TestCurveTargets(t *testing.T) {
	t.Parallel()

	policy, err := control.Template(control.TemplateLegacy)
	require.NoError(t, err)

	servers := rosterOf(t, control.Config{
		Name: "r730xd", Sensors: control.DefaultSensors(), Policy: policy, Limits: config.DefaultLimits(),
		Interval: 10 * time.Second, Observe: true,
	})
	controller, ok := servers.controller("r730xd")
	require.True(t, ok)

	targets := &curveTargets{servers: servers}
	quiet := curve.Curve{{Temp: 45, Percent: 10}, {Temp: 70, Percent: 50}}

	require.NoError(t, targets.SetCurve("r730xd", quiet))
	assert.Equal(t, quiet, controller.Curve())

	require.ErrorIs(t, targets.SetCurve("r730xd", curve.Curve{{Temp: 90, Percent: 10}}), control.ErrCurve)
	require.ErrorIs(t, targets.SetCurve("r720", quiet), errUnknownServer)
}

// TestRoster covers the questions the roster answers from the fleet. A
// server it does not run is unknown to each.
func TestRoster(t *testing.T) {
	t.Parallel()

	quiet := curve.Curve{{Temp: 45, Percent: 10}, {Temp: 70, Percent: 50}}
	policy, err := control.Template(control.TemplateLegacy)
	require.NoError(t, err)

	policy.Curve = quiet
	servers := rosterOf(t, control.Config{
		Name: "r730xd", Sensors: control.DefaultSensors(), Policy: policy, Limits: config.DefaultLimits(),
		Interval: 10 * time.Second, Observe: true,
	})

	assert.Equal(t, []string{"r730xd"}, servers.Names())

	configured, ok := servers.Configured("r730xd")
	require.True(t, ok)
	assert.Equal(t, quiet, configured)

	found, ok := servers.Config("r730xd")
	require.True(t, ok)
	assert.True(t, found.Observe)

	learning, ok := servers.Server("r730xd")
	require.True(t, ok)
	assert.Equal(t, 10*time.Second, learning.Interval)

	assert.Equal(t, []status.Server{{Name: "r730xd", Address: "r730xd.example", Observe: true}}, servers.statuses())

	_, ok = servers.Configured("r720")
	assert.False(t, ok)

	_, ok = servers.Config("r720")
	assert.False(t, ok)

	_, ok = servers.Server("r720")
	assert.False(t, ok)
}

// rosterOf returns a roster over a fleet that holds servers without running
// them. Each server's BMC is a fresh fake.
//
// Parameters:
//   - t: the test.
//   - configs: the servers' controller configurations.
//
// Returns:
//   - *roster: the roster.
func rosterOf(t *testing.T, configs ...control.Config) *roster {
	t.Helper()

	servers := fleet.New(fleet.Config{
		Connect: func(*fleet.Spec) control.Session { return nil }, Log: logger{}, Recorder: recorders(nil),
		Panicked: func(error) {}, Observers: nil,
	})

	for i := range configs {
		require.NoError(t, servers.Add(&fleet.Spec{
			Session: lanplus.Config{Address: configs[i].Name + ".example"}, Control: configs[i],
		}))
	}

	return &roster{fleet: servers}
}

// TestLearner covers the learner the daemon runs. Over a store without
// readings and a server that does not learn, a run changes nothing.
func TestLearner(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")

	past, err := openHistory(t.Context(), cfg.Store, logger{}, time.Now, prometheus.NewRegistry(), nil)
	require.NoError(t, err)
	t.Cleanup(func() { past.close(context.WithoutCancel(t.Context())) })

	servers := rosterOf(t, cfg.Targets[0].Control)
	chosen := fix.service.curves(past, servers)
	fix.service.learner(&cfg, past, chosen, servers).Learn(t.Context())

	revisions, err := past.store.Revisions(t.Context(), cfg.Targets[0].Control.Name, 1)
	require.NoError(t, err)
	assert.Empty(t, revisions)
}
