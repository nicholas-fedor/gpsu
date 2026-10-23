// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package learn

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/curve"
)

// params are the tests' proposal parameters: a 70-degree target with a
// 3-degree margin and 2-percent steps.
var params = Params{Target: 70, Margin: 3, Step: 2, Band: 2, MinPercent: 10, MaxPercent: 100, MinWindows: 2}

// near returns count windows at a control temperature. Each has a
// 22-degree inlet and 200 watts.
//
// Parameters:
//   - control: the control temperature.
//   - count: how many.
//
// Returns:
//   - []Window: the windows.
func near(control float64, count int) []Window {
	windows := make([]Window, 0, count)
	for range count {
		windows = append(windows, Window{CPU: 60, Inlet: 22, Watts: 200, Control: control, Fan: 30})
	}

	return windows
}

// modelOf returns a model of fan speeds and their resistances.
//
// Parameters:
//   - resistances: the resistance at each fan speed.
//
// Returns:
//   - Model: the model.
func modelOf(resistances map[float64]float64) Model {
	windows := make([]Window, 0, len(resistances))
	for fan, resistance := range resistances {
		windows = append(windows, windowAt(fan, resistance))
	}

	return Fit(windows, 1)
}

// TestProposeLowers covers a point running faster than it needs to. It
// falls one step toward the slowest safe speed. The proposal gives its
// predicted CPU.
// Points without windows stay.
func TestProposeLowers(t *testing.T) {
	t.Parallel()

	current := curve.Curve{{Temp: 40, Percent: 20}, {Temp: 60, Percent: 40}, {Temp: 80, Percent: 60}}
	model := modelOf(map[float64]float64{20: 0.2, 40: 0.15})

	proposal, ok := Propose(current, near(60, 3), model, &params)
	require.True(t, ok)
	assert.Equal(t, curve.Curve{{Temp: 40, Percent: 20}, {Temp: 60, Percent: 38}, {Temp: 80, Percent: 60}},
		proposal.Curve)
	require.Len(t, proposal.Changes, 1)
	assert.InDelta(t, 22+200*(0.15+0.05*2/20), proposal.Changes[0].Predicted, 1e-9)
}

// TestProposeRaises covers a point whose own speed the model knows to be
// too slow. It rises one step. A point faster than every speed the model
// knows stays. Nothing says it is too slow.
func TestProposeRaises(t *testing.T) {
	t.Parallel()

	model := modelOf(map[float64]float64{20: 0.4, 40: 0.3})

	proposal, ok := Propose(curve.Curve{{Temp: 40, Percent: 20}, {Temp: 60, Percent: 30}}, near(60, 3), model,
		&params)
	require.True(t, ok)
	assert.InDelta(t, 32, proposal.Curve[1].Percent, 0)

	_, ok = Propose(curve.Curve{{Temp: 40, Percent: 20}, {Temp: 60, Percent: 50}}, near(60, 3), model, &params)
	assert.False(t, ok)
}

// TestProposeKeepsOrder covers a point that would fall below the one
// before. It stops at that point's speed. That way the speed never falls as
// the temperature rises.
func TestProposeKeepsOrder(t *testing.T) {
	t.Parallel()

	current := curve.Curve{{Temp: 50, Percent: 31}, {Temp: 60, Percent: 32}, {Temp: 80, Percent: 60}}
	model := modelOf(map[float64]float64{20: 0.2, 40: 0.15})

	proposal, ok := Propose(current, near(60, 3), model, &params)
	require.True(t, ok)
	assert.InDelta(t, 31, proposal.Curve[1].Percent, 0, "a step would reach 30, but the point before holds 31")
}

// TestProposeLimits covers the hard limits. A point never falls below the
// slowest speed they allow.
func TestProposeLimits(t *testing.T) {
	t.Parallel()

	limited := params
	limited.MinPercent = 19

	model := modelOf(map[float64]float64{10: 0.1, 40: 0.05})

	proposal, ok := Propose(curve.Curve{{Temp: 60, Percent: 20}, {Temp: 80, Percent: 60}}, near(60, 3), model,
		&limited)
	require.True(t, ok)
	assert.InDelta(t, 19, proposal.Curve[0].Percent, 0)
}

// TestProposeWithoutEvidence covers a model that knows no fan speed. It also
// covers too few windows. Nothing moves.
func TestProposeWithoutEvidence(t *testing.T) {
	t.Parallel()

	current := curve.Curve{{Temp: 60, Percent: 40}, {Temp: 80, Percent: 60}}

	_, ok := Propose(current, near(60, 3), Model{}, &params)
	assert.False(t, ok)

	_, ok = Propose(current, near(60, 1), modelOf(map[float64]float64{20: 0.2}), &params)
	assert.False(t, ok)
	assert.True(t, math.IsNaN(Change{Predicted: math.NaN()}.Predicted))
}
