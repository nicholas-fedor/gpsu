// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/curve"
)

// TestCPUGapApply covers a gap in CPU readings. A gap of up to 15 s keeps
// the last decision and says so on its first tick only. A longer gap, a hot
// last reading, an inlet or exhaust at its limit, a missing required inlet,
// and any other handoff all stand.
func TestCPUGapApply(t *testing.T) {
	t.Parallel()

	policy := &Policy{
		Curve: curve.Curve{{Temp: 50, Percent: 10}, {Temp: 70, Percent: 50}}, HandoffControlTemp: 75,
		HandoffInlet: 35, HandoffExhaust: 70, RequireInlet: true,
	}
	start := time.Date(2026, time.October, 30, 18, 24, 47, 0, time.UTC)
	cool := Decision{Reason: "", ControlTemp: 58, Temp: 0, Limit: 0, Percent: 14, Handoff: false}
	warm := Decision{Reason: "", ControlTemp: 66, Temp: 0, Limit: 0, Percent: 32, Handoff: false}
	noCPU := Decision{Reason: ReasonNoCPU, ControlTemp: 0, Temp: 0, Limit: 0, Percent: 0, Handoff: true}
	hot := Decision{Reason: ReasonExhaust, ControlTemp: 66, Temp: 71, Limit: 70, Percent: 0, Handoff: true}
	fine := Readings{CPUs: nil, Inlet: 22, Exhaust: 37, HasInlet: true, HasExhaust: true}

	var gap cpuGap

	got, _ := gap.apply(policy, fine, start, noCPU)
	assert.Equal(t, noCPU, got, "nothing to hold before a reading")

	gap.apply(policy, fine, start, cool)

	got, started := gap.apply(policy, fine, start.Add(5*time.Second), noCPU)
	assert.Equal(t, cool, got)
	assert.True(t, started)

	got, started = gap.apply(policy, fine, start.Add(15*time.Second), noCPU)
	assert.Equal(t, cool, got)
	assert.False(t, started, "the gap was already held")

	reread := noCPU
	reread.limited = []limitedTemp{{reason: ReasonExhaust, temp: 37, limit: 70}}

	got, _ = gap.apply(policy, fine, start.Add(15*time.Second), reread)
	assert.Equal(t, reread.limited, got.limited, "the tick's own readings")

	got, _ = gap.apply(policy, fine, start.Add(20*time.Second), noCPU)
	assert.Equal(t, noCPU, got, "past 15 s")

	for name, tc := range map[string]struct {
		last     Decision
		readings Readings
		decision Decision
	}{
		"warm":        {last: warm, readings: fine, decision: noCPU},
		"hot inlet":   {last: cool, readings: Readings{Inlet: 35, Exhaust: 37, HasInlet: true, HasExhaust: true}, decision: noCPU},
		"hot exhaust": {last: cool, readings: Readings{Inlet: 22, Exhaust: 70, HasInlet: true, HasExhaust: true}, decision: noCPU},
		"no inlet":    {last: cool, readings: Readings{Exhaust: 37, HasExhaust: true}, decision: noCPU},
		"other":       {last: cool, readings: fine, decision: hot},
	} {
		var fresh cpuGap

		fresh.apply(policy, fine, start, tc.last)

		got, _ = fresh.apply(policy, tc.readings, start.Add(5*time.Second), tc.decision)
		assert.Equal(t, tc.decision, got, name)
	}
}
