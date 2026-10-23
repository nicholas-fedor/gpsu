// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package learn_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/learn"
)

// TestLearnFromSimulatedServer covers the steps together. The readings come
// from a simulated server whose physics is known. At a 22-degree inlet and
// 200 watts, its resistance falls from 0.24 at 20 percent to 0.15 at 50
// percent. Holding the hottest CPU under 67 degrees takes 25 percent. Points
// at 30 and 35 percent fall one step toward it. A point at 20 percent runs
// the CPU at 70 degrees. It rises one step.
func TestLearnFromSimulatedServer(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, time.October, 22, 0, 0, 0, 0, time.UTC)

	ticks := make([]learn.Tick, 0, 3*4*6*30)

	for day := range 3 {
		for i, fan := range []float64{20, 30, 40, 50} {
			from := start.Add(time.Duration(day)*24*time.Hour + time.Duration(i)*time.Hour)
			cpu := 22 + 200*(0.3-0.003*fan)

			for tick := range 6 * 30 {
				ticks = append(ticks, learn.Tick{
					Time: from.Add(time.Duration(tick) * 10 * time.Second), CPU: cpu, Inlet: 22, Watts: 200,
					Control: cpu + 15, Fan: fan,
				})
			}
		}
	}

	windows := learn.Steady(ticks, &learn.SteadyRules{
		Settle: 3 * time.Minute, Duration: 10 * time.Minute, Gap: time.Minute, CPUSpread: 2, InletSpread: 1,
		WattsSpread: 0.1,
	})
	require.Len(t, windows, 12)

	model := learn.Fit(windows, 3)

	proposal, ok := learn.Propose(curve.Curve{{Temp: 79, Percent: 30}, {Temp: 85, Percent: 35}}, windows, model,
		&learn.Params{Target: 70, Margin: 3, Step: 2, Band: 2, MinPercent: 10, MaxPercent: 100, MinWindows: 3})
	require.True(t, ok)
	assert.InDelta(t, 28, proposal.Curve[0].Percent, 0, "64 degrees at 30 percent leaves room to slow")
	assert.InDelta(t, 33, proposal.Curve[1].Percent, 0, "the same load at 35 percent also has room to slow")

	hot, ok := learn.Propose(curve.Curve{{Temp: 85, Percent: 20}, {Temp: 90, Percent: 60}}, windows, model,
		&learn.Params{Target: 70, Margin: 3, Step: 2, Band: 2, MinPercent: 10, MaxPercent: 100, MinWindows: 3})
	require.True(t, ok)
	assert.InDelta(t, 22, hot.Curve[0].Percent, 0, "70 degrees at 20 percent is too hot, so the point rises")
}
