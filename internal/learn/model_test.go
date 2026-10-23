// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package learn

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// windowAt returns a steady window at a fan speed whose CPU rises a
// resistance per watt above a 22-degree inlet at 200 watts.
//
// Parameters:
//   - fan: the fan speed.
//   - resistance: the CPU's rise per watt.
//
// Returns:
//   - Window: the window.
func windowAt(fan, resistance float64) Window {
	return Window{CPU: 22 + 200*resistance, Inlet: 22, Watts: 200, Control: 37 + 200*resistance, Fan: fan}
}

// TestFit covers the fit. Each fan speed with enough windows gets their
// median resistance. Others are left out. Windows without power or a rise
// count for nothing.
func TestFit(t *testing.T) {
	t.Parallel()

	model := Fit([]Window{
		windowAt(20, 0.20), windowAt(20, 0.22), windowAt(20, 0.21),
		windowAt(40, 0.15), windowAt(40, 0.16),
		windowAt(60, 0.10),
		{CPU: 50, Inlet: 22, Watts: 0, Fan: 60},
		{CPU: 20, Inlet: 22, Watts: 200, Fan: 60},
	}, 2)

	slowest, fastest, ok := model.Range()
	assert.True(t, ok)
	assert.InDelta(t, 20, slowest, 0)
	assert.InDelta(t, 40, fastest, 0)

	resistance, ok := model.Resistance(20)
	assert.True(t, ok)
	assert.InDelta(t, 0.21, resistance, 1e-9)

	resistance, ok = model.Resistance(30)
	assert.True(t, ok)
	assert.InDelta(t, (0.21+0.155)/2, resistance, 1e-9, "between known speeds, the fit is linear")

	_, ok = model.Resistance(50)
	assert.False(t, ok, "the fit never guesses past the speeds it knows")

	_, _, ok = Fit(nil, 1).Range()
	assert.False(t, ok)

	_, ok = Fit(nil, 1).Resistance(20)
	assert.False(t, ok)
}

// TestFitNeverRises covers resistances that rise with the fan speed. The
// physics forbids that. Neighbors are pooled until none rises. Each is
// weighted by its windows.
func TestFitNeverRises(t *testing.T) {
	t.Parallel()

	model := Fit([]Window{
		windowAt(20, 0.20), windowAt(30, 0.30), windowAt(30, 0.30), windowAt(40, 0.10),
	}, 1)

	for fan, want := range map[float64]float64{20: 0.8 / 3, 30: 0.8 / 3, 40: 0.10} {
		resistance, ok := model.Resistance(fan)
		assert.True(t, ok)
		assert.InDelta(t, want, resistance, 1e-9, "%+v", fan)
	}
}

// TestMedian covers the middle of an odd and an even count.
func TestMedian(t *testing.T) {
	t.Parallel()

	assert.InDelta(t, 2, median([]float64{3, 1, 2}), 0)
	assert.InDelta(t, 2.5, median([]float64{4, 1, 3, 2}), 0)
}
