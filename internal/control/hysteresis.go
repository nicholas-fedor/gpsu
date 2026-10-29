// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import "math"

// hold keeps the control temperature a curve reads between ticks.
type hold struct {
	// temp is the control temperature the curve reads.
	temp float64

	// holding reports that temp is set.
	holding bool
}

// apply reads the curve at the held control temperature. The held
// temperature follows the control temperature, shifted, once that moves more
// than the policy's hysteresis from it. A handoff lets go of it. The next
// decision then starts from its own control temperature. The decision keeps
// its own control temperature for the limits.
//
// Parameters:
//   - policy: the policy that decided.
//   - decision: its decision.
//   - shift: degrees added to the control temperature the curve reads, such
//     as an inlet hold's.
//
// Returns:
//   - Decision: the decision with the curve read at the held temperature.
func (h *hold) apply(policy *Policy, decision Decision, shift float64) Decision {
	if decision.Handoff {
		h.holding = false

		return decision
	}

	if temp := decision.ControlTemp + shift; !h.holding || math.Abs(temp-h.temp) > policy.Hysteresis {
		h.temp, h.holding = temp, true
	}

	decision.Percent = policy.Curve.Percent(h.temp)

	return decision
}
