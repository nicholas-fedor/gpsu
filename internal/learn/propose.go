// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package learn

import (
	"math"
	"slices"

	"github.com/nicholas-fedor/gpsu/internal/curve"
)

// Params say what a proposal aims for and how far it may go.
type Params struct {
	// Target is the hottest a CPU should run, in degrees Celsius.
	Target float64

	// Margin keeps the prediction this far under the target.
	Margin float64

	// Step is the most a point moves in one proposal, in percent.
	Step float64

	// Band counts a window for a point when their control temperatures are
	// this close.
	Band float64

	// MinPercent is the slowest the hard limits allow.
	MinPercent float64

	// MaxPercent is the fastest the hard limits allow.
	MaxPercent float64

	// MinWindows is the fewest windows a point needs to move.
	MinWindows int
}

// Change is one curve point a proposal moves.
type Change struct {
	// Temp is the point's control temperature.
	Temp float64

	// From is its speed now, in percent.
	From float64

	// To is its proposed speed, in percent.
	To float64

	// Predicted is the hottest CPU the model predicts at To, or NaN when
	// To is past the fan speeds it knows.
	Predicted float64
}

// Proposal is a curve learning proposes.
type Proposal struct {
	// Curve is the proposed curve.
	Curve curve.Curve

	// Changes are the points it moves.
	Changes []Change
}

// condition is how a server runs near one curve point.
type condition struct {
	// inlet is the inlet, in degrees Celsius.
	inlet float64

	// watts is the highest power seen there.
	watts float64
}

// fanStep is how finely a proposal searches the fan speeds, in percent.
const fanStep = 1

// Propose moves each curve point toward the slowest fan speed that keeps
// the hottest CPU under the target, less the margin. A point whose own speed
// the model knows to be too slow rises one step. A point moves at most one
// step. A point without enough windows near it stays. The proposal keeps
// within the hard limits, and its speed never falls as the temperature
// rises.
//
// Parameters:
//   - current: the curve the server runs.
//   - windows: the steady windows.
//   - model: the thermal model.
//   - params: what the proposal aims for and how far it may go.
//
// Returns:
//   - Proposal: the proposal.
//   - bool: false when no point moves.
func Propose(current curve.Curve, windows []Window, model Model, params *Params) (Proposal, bool) {
	proposed := slices.Clone(current)

	for i, point := range current {
		proposed[i].Percent = moved(point, windows, model, params)
	}

	for i := 1; i < len(proposed); i++ {
		proposed[i].Percent = max(proposed[i].Percent, proposed[i-1].Percent)
	}

	proposal := Proposal{Curve: proposed, Changes: nil}

	for i, point := range proposed {
		if point.Percent == current[i].Percent {
			continue
		}

		change := Change{Temp: point.Temp, From: current[i].Percent, To: point.Percent, Predicted: math.NaN()}

		if near, ok := conditionNear(windows, point.Temp, params); ok {
			if resistance, known := model.Resistance(point.Percent); known {
				change.Predicted = near.inlet + near.watts*resistance
			}
		}

		proposal.Changes = append(proposal.Changes, change)
	}

	return proposal, len(proposal.Changes) > 0
}

// moved returns a point's speed after one step toward the slowest safe
// speed. A point whose own speed the model knows to be too slow rises one
// step. A point without the evidence to move keeps its speed.
//
// Parameters:
//   - point: the point.
//   - windows: the steady windows.
//   - model: the thermal model.
//   - params: what the proposal aims for and how far it may go.
//
// Returns:
//   - float64: the speed, in percent, within the hard limits.
func moved(point curve.Point, windows []Window, model Model, params *Params) float64 {
	near, ok := conditionNear(windows, point.Temp, params)
	if !ok {
		return point.Percent
	}

	needed, ok := slowestSafe(model, near, params)
	if !ok {
		return point.Percent
	}

	if math.IsInf(needed, 1) {
		if _, known := model.Resistance(point.Percent); !known {
			return point.Percent
		}

		needed = point.Percent + params.Step
	}

	step := min(max(needed-point.Percent, -params.Step), params.Step)

	return min(max(point.Percent+step, params.MinPercent), params.MaxPercent)
}

// conditionNear returns how the server runs near a control temperature.
//
// Parameters:
//   - windows: the steady windows.
//   - temp: the control temperature.
//   - params: the band and the fewest windows.
//
// Returns:
//   - condition: the median inlet and the highest power.
//   - bool: false when too few windows are near.
func conditionNear(windows []Window, temp float64, params *Params) (condition, bool) {
	var inlets []float64

	near := condition{inlet: 0, watts: 0}

	for _, window := range windows {
		if math.Abs(window.Control-temp) <= params.Band {
			inlets = append(inlets, window.Inlet)
			near.watts = max(near.watts, window.Watts)
		}
	}

	if len(inlets) < params.MinWindows || len(inlets) == 0 {
		return condition{}, false
	}

	near.inlet = median(inlets)

	return near, true
}

// slowestSafe returns the slowest known fan speed that keeps the predicted
// hottest CPU under the target less the margin.
//
// Parameters:
//   - model: the thermal model.
//   - near: how the server runs near the point.
//   - params: the target and the margin.
//
// Returns:
//   - float64: the speed, in percent, or +Inf when no known speed is fast
//     enough.
//   - bool: false when the model knows no fan speed.
func slowestSafe(model Model, near condition, params *Params) (float64, bool) {
	slowest, fastest, ok := model.Range()
	if !ok {
		return 0, false
	}

	limit := params.Target - params.Margin
	safe := func(fan float64) bool {
		resistance, _ := model.Resistance(fan)

		return near.inlet+near.watts*resistance <= limit
	}

	for fan := slowest; fan < fastest; fan += fanStep {
		if safe(fan) {
			return fan, true
		}
	}

	if safe(fastest) {
		return fastest, true
	}

	return math.Inf(1), true
}
