// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package learn

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// start is when the tests' ticks begin.
var start = time.Date(2026, time.October, 22, 0, 0, 0, 0, time.UTC)

// rules are the tests' steady-state rules.
var rules = SteadyRules{
	Settle: 3 * time.Minute, Duration: 10 * time.Minute, Gap: time.Minute, CPUSpread: 2, InletSpread: 1,
	WattsSpread: 0.1,
}

// run returns ticks every 10 seconds at one fan speed and steady readings.
//
// Parameters:
//   - from: when the first tick runs.
//   - minutes: how long they run.
//   - fan: the fan speed.
//   - cpu: the hottest CPU.
//
// Returns:
//   - []Tick: the ticks.
func run(from time.Time, minutes int, fan, cpu float64) []Tick {
	ticks := make([]Tick, 0, minutes*6)
	for i := range minutes * 6 {
		ticks = append(ticks, Tick{
			Time: from.Add(time.Duration(i) * 10 * time.Second), CPU: cpu, Inlet: 22, Watts: 200, Control: cpu + 15,
			Fan: fan,
		})
	}

	return ticks
}

// TestSteady covers finding steady windows. A long run at one fan speed
// gives one window that starts once the readings settle. A fan change and a
// gap each end a window. Readings that move too far end one too. A stretch
// shorter than the least duration gives none.
func TestSteady(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		ticks []Tick
		want  []float64
	}{
		"one run": {ticks: run(start, 30, 20, 50), want: []float64{20}},
		"fan change": {
			ticks: append(run(start, 20, 20, 50), run(start.Add(20*time.Minute), 20, 30, 48)...),
			want:  []float64{20, 30},
		},
		"gap": {
			ticks: append(run(start, 20, 20, 50), run(start.Add(30*time.Minute), 20, 20, 50)...),
			want:  []float64{20, 20},
		},
		"moving": {
			ticks: append(run(start, 20, 20, 50), run(start.Add(20*time.Minute), 20, 20, 55)...),
			want:  []float64{20, 20},
		},
		"short": {ticks: run(start, 12, 20, 50), want: []float64{}},
		"none":  {ticks: nil, want: []float64{}},
	} {
		windows := Steady(test.ticks, &rules)

		fans := make([]float64, 0, len(windows))
		for _, window := range windows {
			fans = append(fans, window.Fan)
		}

		assert.Equal(t, test.want, fans, name)
	}
}

// TestSteadyWindow covers a window's readings. They are the means of its
// ticks. The window starts once the readings settle.
func TestSteadyWindow(t *testing.T) {
	t.Parallel()

	ticks := run(start, 30, 20, 50)
	for i := range ticks {
		ticks[i].CPU += float64(i % 2)
	}

	windows := Steady(ticks, &rules)
	require.Len(t, windows, 1)
	assert.Equal(t, start.Add(3*time.Minute), windows[0].Start)
	assert.InDelta(t, 50.5, windows[0].CPU, 0.01)
	assert.InDelta(t, 22, windows[0].Inlet, 0)
	assert.InDelta(t, 200, windows[0].Watts, 0)
	assert.InDelta(t, 65, windows[0].Control, 0.01)
}
