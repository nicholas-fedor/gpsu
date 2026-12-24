// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package curve

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sample is a three-point curve. It holds 20 percent up to 40 degrees. It
// rises to 50 percent at 60 and 100 percent at 80.
var sample = Curve{{Temp: 40, Percent: 20}, {Temp: 60, Percent: 50}, {Temp: 80, Percent: 100}}

// TestPercent covers interpolation between points, the flat ends, and exact
// points.
func TestPercent(t *testing.T) {
	t.Parallel()

	for temp, want := range map[float64]float64{
		-10: 20, 40: 20, 50: 35, 60: 50, 70: 75, 80: 100, 120: 100,
	} {
		assert.InDelta(t, want, sample.Percent(temp), 1e-9, "%g degrees", temp)
	}

	assert.InDelta(t, float64(MaxPercent), Curve(nil).Percent(50), 0, "an empty curve fails safe")
}

// TestValidate covers a valid curve and each rejection.
func TestValidate(t *testing.T) {
	t.Parallel()

	require.NoError(t, sample.Validate())

	for name, invalid := range map[string]Curve{
		"one point":         {{Temp: 40, Percent: 20}},
		"falling speed":     {{Temp: 40, Percent: 50}, {Temp: 60, Percent: 20}},
		"repeated temp":     {{Temp: 40, Percent: 20}, {Temp: 40, Percent: 30}},
		"above 100 percent": {{Temp: 40, Percent: 20}, {Temp: 60, Percent: 120}},
		"negative percent":  {{Temp: 40, Percent: -1}, {Temp: 60, Percent: 20}},
		"NaN speed":         {{Temp: 40, Percent: 20}, {Temp: 60, Percent: math.NaN()}},
		"NaN temperature":   {{Temp: math.NaN(), Percent: 20}, {Temp: 60, Percent: 30}},
		"infinite top":      {{Temp: 40, Percent: 20}, {Temp: math.Inf(1), Percent: 30}},
	} {
		require.ErrorIs(t, invalid.Validate(), ErrInvalid, name)
	}
}

// TestSteps covers each step's range and values above every bound. It also
// covers an empty list and validation.
func TestSteps(t *testing.T) {
	t.Parallel()

	steps := Steps{{UpTo: 20, Add: 0}, {UpTo: 21, Add: 10}, {UpTo: 24, Add: 15}}

	for value, want := range map[float64]float64{18: 0, 20: 0, 20.5: 10, 21: 10, 22: 15, 24: 15, 30: 15} {
		assert.InDelta(t, want, steps.Offset(value), 0, "%g", value)
	}

	assert.Zero(t, Steps(nil).Offset(30))
	require.NoError(t, steps.Validate())

	for name, invalid := range map[string]Steps{
		"falling bound":  {{UpTo: 21, Add: 0}, {UpTo: 20, Add: 1}},
		"NaN only bound": {{UpTo: math.NaN(), Add: 0}},
		"NaN offset":     {{UpTo: 20, Add: 0}, {UpTo: 21, Add: math.NaN()}},
	} {
		require.ErrorIs(t, invalid.Validate(), ErrInvalid, name)
	}
}
