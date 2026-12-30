// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/curve"
)

// scriptSteps is the effective step table of the tuned legacy script: each
// integer temperature from 55 to 74 and the speed its first matching step
// sets.
var scriptSteps = [][2]int{
	{55, 10},
	{56, 11},
	{57, 12},
	{58, 14},
	{59, 15},
	{60, 17},
	{61, 19},
	{62, 22},
	{63, 24},
	{64, 27},
	{65, 30},
	{66, 34},
	{67, 38},
	{68, 43},
	{69, 48},
	{70, 54},
	{71, 60},
	{72, 67},
	{73, 75},
	{74, 85},
}

// scriptDecision reproduces the legacy script's CPU mode as the script computes
// it. It does so independently of [Policy]. It takes the integer average of
// two CPUs. Past a 15-degree spread it takes the hotter one. It adds a
// modifier from an inlet table. The table's top step forces the iDRAC. An
// exhaust of 65 or more does too. The speed is the first step at or above the
// result.
//
// Parameters:
//   - cpu1, cpu2: the CPU temperatures.
//   - inlet: the inlet temperature, or -1 when missing.
//   - exhaust: the exhaust temperature, or -1 when missing.
//
// Returns:
//   - int: the fan speed, or -1 for "hand control to the iDRAC".
func scriptDecision(cpu1, cpu2, inlet, exhaust int) int {
	const maxMod, maxTemp = 69, 75

	cpu := (cpu1 + cpu2) / 2
	if high, low := max(cpu1, cpu2), min(cpu1, cpu2); high-low > 15 {
		cpu = high
	}

	modifier := 0

	switch {
	case inlet < 0:
	case inlet >= 26:
		modifier = maxMod
	case inlet <= 20:
	case inlet <= 21:
		modifier = 10
	case inlet <= 24:
		modifier = 15
	default:
		modifier = 20
	}

	if exhaust >= 65 {
		modifier = maxMod
	}

	control := cpu + modifier
	if control >= maxTemp {
		return -1
	}

	for _, step := range scriptSteps {
		if control <= step[0] {
			return step[1]
		}
	}

	return -1
}

// TestLegacyMatchesScript covers the r730xd-legacy template against the
// script's own lookup. It checks every integer reading the script sees in
// practice. Passive mode beside the old timer then shows no false
// differences.
func TestLegacyMatchesScript(t *testing.T) {
	t.Parallel()

	policy, err := Template(TemplateLegacy)
	require.NoError(t, err)

	for cpu1 := 30; cpu1 <= 85; cpu1++ {
		for cpu2 := 30; cpu2 <= 85; cpu2++ {
			for inlet := -1; inlet <= 28; inlet++ {
				for _, exhaust := range []int{-1, 40, 64, 65, 70} {
					want := scriptDecision(cpu1, cpu2, inlet, exhaust)
					got := policy.Decide(Readings{
						CPUs: []float64{float64(cpu1), float64(cpu2)}, Inlet: float64(inlet), Exhaust: float64(exhaust),
						HasInlet: inlet >= 0, HasExhaust: exhaust >= 0,
					})

					if want < 0 {
						require.True(t, got.Handoff, "cpus %d/%d inlet %d exhaust %d", cpu1, cpu2, inlet, exhaust)

						continue
					}

					require.False(t, got.Handoff, "cpus %d/%d inlet %d exhaust %d", cpu1, cpu2, inlet, exhaust)
					require.InDelta(t, float64(want), got.Percent, 1e-9,
						"cpus %d/%d inlet %d exhaust %d", cpu1, cpu2, inlet, exhaust)
				}
			}
		}
	}
}

// TestDecideReasons covers each handoff reason and a normal decision of a
// template on the hottest CPU. A temperature at its limit comes with the
// reading and the limit. The inlet comes before the control temperature when
// both are at their limits. A missing reading is not hot. The control
// temperature is kept whenever a CPU was read.
func TestDecideReasons(t *testing.T) {
	t.Parallel()

	policy, err := Template(TemplateBalanced)
	require.NoError(t, err)

	tests := []struct {
		readings Readings
		want     Decision
	}{
		{
			readings: Readings{CPUs: nil, Inlet: 22, HasInlet: true},
			want: Decision{
				Reason: ReasonNoCPU, ControlTemp: 0, Temp: 0, Limit: 0, Percent: 0, Handoff: true,
				limited: []limitedTemp{{reason: ReasonInlet, temp: 22, limit: 35}},
			},
		},
		{
			readings: Readings{CPUs: []float64{50}, HasInlet: false},
			want: Decision{
				Reason: ReasonNoInlet, ControlTemp: 50, Temp: 0, Limit: 0, Percent: 0, Handoff: true,
				limited: []limitedTemp{{reason: ReasonControlTemp, temp: 50, limit: 85}},
			},
		},
		{
			readings: Readings{CPUs: []float64{50}, Inlet: 36, HasInlet: true},
			want: Decision{
				Reason: ReasonInlet, ControlTemp: 50, Temp: 36, Limit: 35, Percent: 0, Handoff: true,
				limited: []limitedTemp{
					{reason: ReasonInlet, temp: 36, limit: 35}, {reason: ReasonControlTemp, temp: 50, limit: 85},
				},
			},
		},
		{
			readings: Readings{CPUs: []float64{90}, Inlet: 36, HasInlet: true},
			want: Decision{
				Reason: ReasonInlet, ControlTemp: 90, Temp: 36, Limit: 35, Percent: 0, Handoff: true,
				limited: []limitedTemp{
					{reason: ReasonInlet, temp: 36, limit: 35}, {reason: ReasonControlTemp, temp: 90, limit: 85},
				},
			},
		},
		{
			readings: Readings{CPUs: []float64{50}, Inlet: 22, HasInlet: true, Exhaust: 72, HasExhaust: true},
			want: Decision{
				Reason: ReasonExhaust, ControlTemp: 50, Temp: 72, Limit: 70, Percent: 0, Handoff: true,
				limited: []limitedTemp{
					{reason: ReasonInlet, temp: 22, limit: 35},
					{reason: ReasonExhaust, temp: 72, limit: 70},
					{reason: ReasonControlTemp, temp: 50, limit: 85},
				},
			},
		},
		{
			readings: Readings{CPUs: []float64{50, 86}, Inlet: 22, HasInlet: true},
			want: Decision{
				Reason: ReasonControlTemp, ControlTemp: 86, Temp: 86, Limit: 85, Percent: 0, Handoff: true,
				limited: []limitedTemp{
					{reason: ReasonInlet, temp: 22, limit: 35}, {reason: ReasonControlTemp, temp: 86, limit: 85},
				},
			},
		},
	}

	for _, test := range tests {
		decision := policy.Decide(test.readings)

		assert.Equal(t, test.want, decision)
		assert.Equal(t, test.want.Limit != 0, decision.Reason.Hot(), string(test.want.Reason))
	}

	decision := policy.Decide(Readings{CPUs: []float64{40, 65}, Inlet: 22, HasInlet: true})
	assert.Equal(t, Decision{
		Reason: "", ControlTemp: 65, Temp: 0, Limit: 0, Percent: 35, Handoff: false,
		limited: []limitedTemp{
			{reason: ReasonInlet, temp: 22, limit: 35}, {reason: ReasonControlTemp, temp: 65, limit: 85},
		},
	}, decision, "the hottest CPU sets the speed")
}

// TestReasons covers what each reason is about and which ones keep the server
// safe.
func TestReasons(t *testing.T) {
	t.Parallel()

	tests := map[Reason]struct {
		// temperature is the temperature it is about.
		temperature string

		// hot reports a temperature at its limit.
		hot bool

		// protects reports a reason that keeps the server safe.
		protects bool
	}{
		"":                {temperature: "", hot: false, protects: false},
		ReasonOverride:    {temperature: "", hot: false, protects: false},
		ReasonReadFailed:  {temperature: "", hot: false, protects: true},
		ReasonTooWarm:     {temperature: "", hot: false, protects: true},
		ReasonNoCPU:       {temperature: "CPU temperature", hot: false, protects: true},
		ReasonNoInlet:     {temperature: "inlet temperature", hot: false, protects: true},
		ReasonInlet:       {temperature: "inlet temperature", hot: true, protects: true},
		ReasonExhaust:     {temperature: "exhaust temperature", hot: true, protects: true},
		ReasonControlTemp: {temperature: "control temperature", hot: true, protects: true},
	}

	for reason, test := range tests {
		assert.Equal(t, test.temperature, reason.Temperature(), string(reason))
		assert.Equal(t, test.hot, reason.Hot(), string(reason))
		assert.Equal(t, test.protects, reason.Protects(), string(reason))
	}
}

// TestAverage covers an untruncated average within the spread limit.
func TestAverage(t *testing.T) {
	t.Parallel()

	policy := Policy{
		Curve:     curve.Curve{{Temp: 40, Percent: 10}, {Temp: 80, Percent: 90}},
		Aggregate: AggregateAverage, SpreadLimit: 20, HandoffControlTemp: 90,
	}

	assert.InDelta(t, 60.5, policy.Decide(Readings{CPUs: []float64{60, 61}}).ControlTemp, 1e-9)
}

// TestValidateTemplates covers every built-in template and each policy
// rejection.
func TestValidateTemplates(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []string{TemplateBalanced, TemplatePerformance, TemplateQuiet, TemplateLegacy}, TemplateNames())

	for _, name := range TemplateNames() {
		policy, err := Template(name)
		require.NoError(t, err)
		require.NoError(t, policy.Validate(), name)
	}

	_, err := Template("loud")
	require.ErrorIs(t, err, ErrUnknownTemplate)

	valid, err := Template(TemplateQuiet)
	require.NoError(t, err)

	for name, change := range map[string]func(*Policy){
		"curve":     func(p *Policy) { p.Curve = nil },
		"steps":     func(p *Policy) { p.InletOffsets = curve.Steps{{UpTo: 2}, {UpTo: 1}} },
		"aggregate": func(p *Policy) { p.Aggregate = "median" },
		"handoff":   func(p *Policy) { p.HandoffControlTemp = 10 },
		"negative":  func(p *Policy) { p.SpreadLimit = -1 },

		"negative hysteresis": func(p *Policy) { p.Hysteresis = -1 },

		"NaN control temperature": func(p *Policy) { p.HandoffControlTemp = math.NaN() },
		"NaN inlet":               func(p *Policy) { p.HandoffInlet = math.NaN() },
		"NaN exhaust":             func(p *Policy) { p.HandoffExhaust = math.NaN() },
		"NaN spread":              func(p *Policy) { p.SpreadLimit = math.NaN() },
		"NaN hysteresis":          func(p *Policy) { p.Hysteresis = math.NaN() },
	} {
		policy := valid
		change(&policy)
		require.ErrorIs(t, policy.Validate(), curve.ErrInvalid, name)
	}
}

// TestTemplateIsACopy covers a caller changing a template's curve without
// changing the built-in one.
func TestTemplateIsACopy(t *testing.T) {
	t.Parallel()

	first, err := Template(TemplateLegacy)
	require.NoError(t, err)

	first.Curve[0].Percent = 99

	second, err := Template(TemplateLegacy)
	require.NoError(t, err)
	assert.InDelta(t, 10, second.Curve[0].Percent, 0)
}
