// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"slices"
	"time"
)

// cpuGap keeps the last fan speed through a short gap in CPU readings. An
// iDRAC sometimes reports its CPU temperatures unavailable for a few
// seconds. Handing the fans to it then would run them loud for the whole
// handoff hold.
type cpuGap struct {
	// at is when the last decision from CPU readings was made.
	at time.Time

	// last is the last decision made from CPU readings.
	last Decision

	// held reports that last is set.
	held bool

	// holding reports a gap the last speed holds through.
	holding bool
}

// Bounds of a CPU gap.
const (
	// gapGrace is the longest gap in CPU readings that keeps the last speed.
	gapGrace = 15 * time.Second

	// gapMargin is how many degrees below its limit the last control
	// temperature must have been.
	gapMargin = 10
)

// apply returns the decision a tick acts on. A decision without CPU readings
// keeps the last decision made from them when all of these hold:
//   - The last one is at most 15 s old.
//   - Its control temperature was at least 10 degrees below the limit.
//   - The inlet and the exhaust read within their limits, and a required
//     inlet read.
//
// Any other handoff stands. The decision kept carries the tick's own inlet and
// exhaust readings.
//
// Parameters:
//   - policy: the policy that decided.
//   - readings: the tick's readings.
//   - now: the tick's time.
//   - decision: the policy's decision.
//
// Returns:
//   - Decision: the decision to act on.
//   - bool: true on the first tick of a gap the last speed holds through.
func (g *cpuGap) apply(policy *Policy, readings Readings, now time.Time, decision Decision) (Decision, bool) {
	if !decision.Handoff {
		g.last, g.at, g.held, g.holding = decision, now, true, false

		return decision, false
	}

	if !g.bridges(policy, readings, now, decision) {
		g.holding = false

		return decision, false
	}

	started := !g.holding

	g.holding = true

	kept := g.last

	kept.limited = decision.limited

	return kept, started
}

// bridges reports whether the last speed may hold through a handoff.
//
// Parameters:
//   - policy: the policy that decided.
//   - readings: the tick's readings.
//   - now: the tick's time.
//   - decision: the policy's handoff.
//
// Returns:
//   - bool: true for a short gap in CPU readings with every other reading
//     within its limit.
func (g *cpuGap) bridges(policy *Policy, readings Readings, now time.Time, decision Decision) bool {
	switch {
	case decision.Reason != ReasonNoCPU || !g.held || now.Sub(g.at) > gapGrace:
		return false
	case g.last.ControlTemp > policy.HandoffControlTemp-gapMargin:
		return false
	case policy.RequireInlet && !readings.HasInlet:
		return false
	default:
		return !slices.ContainsFunc(policy.limited(readings, g.last.ControlTemp), limitedTemp.atLimit)
	}
}
