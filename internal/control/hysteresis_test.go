// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/curve"
)

// TestHoldApply covers the held control temperature. The first decision
// sets it. A change within the hysteresis keeps it. A larger change moves
// it. A handoff lets go of it. A shift moves what the curve reads. The
// decision keeps its own control temperature for the limits.
func TestHoldApply(t *testing.T) {
	t.Parallel()

	policy := &Policy{Curve: curve.Curve{{Temp: 50, Percent: 10}, {Temp: 70, Percent: 50}}, Hysteresis: 1}
	decide := func(temp float64) Decision {
		return Decision{Reason: "", ControlTemp: temp, Temp: 0, Limit: 0, Percent: policy.Curve.Percent(temp), Handoff: false}
	}

	var held hold

	assert.InDelta(t, 30, held.apply(policy, decide(60), 0).Percent, 1e-9, "the first sets it")

	within := held.apply(policy, decide(61), 0)
	assert.InDelta(t, 30, within.Percent, 1e-9, "a degree is within the hysteresis")
	assert.InDelta(t, 61, within.ControlTemp, 1e-9, "the decision keeps its own temperature")

	assert.InDelta(t, 33, held.apply(policy, decide(61.5), 0).Percent, 1e-9, "more than a degree moves it")

	handoff := Decision{Reason: ReasonNoCPU, ControlTemp: 0, Temp: 0, Limit: 0, Percent: 0, Handoff: true}
	assert.Equal(t, handoff, held.apply(policy, handoff, 0))
	assert.InDelta(t, 32, held.apply(policy, decide(61), 0).Percent, 1e-9, "after a handoff it starts again")

	shifted := held.apply(policy, decide(61), -5)
	assert.InDelta(t, 22, shifted.Percent, 1e-9, "a shift moves the temperature the curve reads")
	assert.InDelta(t, 61, shifted.ControlTemp, 1e-9, "the limits still read the decision's own")
}
