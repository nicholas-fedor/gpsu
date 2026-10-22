// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"testing"
	"time"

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

// TestConfiguredCurves covers each server's curve from the configuration,
// by name.
func TestConfiguredCurves(t *testing.T) {
	t.Parallel()

	quiet := curve.Curve{{Temp: 45, Percent: 10}}

	assert.Equal(t, map[string]curve.Curve{"r730xd": quiet}, configuredCurves([]config.Target{{
		Control: control.Config{Name: "r730xd", Policy: control.Policy{Curve: quiet}},
	}}))
}
