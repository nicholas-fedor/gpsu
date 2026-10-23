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
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// TestCurveTargets covers running a curve on a server's controller. The
// controller takes a curve its policy can run and refuses one it cannot. A
// server without a controller is unknown.
func TestCurveTargets(t *testing.T) {
	t.Parallel()

	policy, err := control.Template(control.TemplateLegacy)
	require.NoError(t, err)

	controller, err := control.New(&control.Config{
		Name: "r730xd", Sensors: control.DefaultSensors(), Policy: policy, Limits: config.DefaultLimits(),
		Interval: 10 * time.Second, Observe: true,
	}, nil, nil, nil)
	require.NoError(t, err)

	targets := &curveTargets{controllers: map[string]*control.Controller{"r730xd": controller}}
	quiet := curve.Curve{{Temp: 45, Percent: 10}, {Temp: 70, Percent: 50}}

	require.NoError(t, targets.SetCurve("r730xd", quiet))
	assert.Equal(t, quiet, controller.Curve())

	require.ErrorIs(t, targets.SetCurve("r730xd", curve.Curve{{Temp: 90, Percent: 10}}), control.ErrCurve)
	require.ErrorIs(t, targets.SetCurve("r720", quiet), errUnknownServer)
}

// TestConfiguredCurves covers each server's curve from the configuration.
// The curves are keyed by server name.
func TestConfiguredCurves(t *testing.T) {
	t.Parallel()

	quiet := curve.Curve{{Temp: 45, Percent: 10}}

	assert.Equal(t, map[string]curve.Curve{"r730xd": quiet}, configuredCurves([]config.Target{{
		Control: control.Config{Name: "r730xd", Policy: control.Policy{Curve: quiet}},
	}}))
}

// TestLearner covers the learner the daemon runs. Over a store without
// readings and a server that does not learn, a run changes nothing.
func TestLearner(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")

	past, err := openHistory(t.Context(), cfg.Store, logger{}, time.Now, prometheus.NewRegistry(), nil)
	require.NoError(t, err)
	t.Cleanup(func() { past.close(context.WithoutCancel(t.Context())) })

	chosen, _ := fix.service.curves(&cfg, past)
	fix.service.learner(&cfg, past, chosen).Learn(t.Context())

	revisions, err := past.store.Revisions(t.Context(), cfg.Targets[0].Control.Name, 1)
	require.NoError(t, err)
	assert.Empty(t, revisions)
}
