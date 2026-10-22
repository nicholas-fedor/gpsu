// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package learn

import (
	"slices"
	"time"
)

// Tick is one control tick while gpsu set the fans.
type Tick struct {
	// Time is when it ran.
	Time time.Time

	// CPU is the hottest CPU, in degrees Celsius.
	CPU float64

	// Inlet is the inlet temperature, in degrees Celsius.
	Inlet float64

	// Watts is the system power.
	Watts float64

	// Control is the control temperature the curve was read at.
	Control float64

	// Fan is the fan speed gpsu set, in percent.
	Fan float64
}

// Window is a stretch of ticks with one fan speed and settled readings.
type Window struct {
	// Start is its first tick's time.
	Start time.Time

	// End is its last tick's time.
	End time.Time

	// CPU is the hottest CPU's mean, in degrees Celsius.
	CPU float64

	// Inlet is the inlet's mean, in degrees Celsius.
	Inlet float64

	// Watts is the power's mean.
	Watts float64

	// Control is the control temperature's mean.
	Control float64

	// Fan is the fan speed, in percent.
	Fan float64
}

// SteadyRules say when readings have settled.
type SteadyRules struct {
	// Settle is how long after a fan speed changes the readings still move.
	Settle time.Duration

	// Duration is the least a window lasts.
	Duration time.Duration

	// Gap is the longest pause between two ticks of one window.
	Gap time.Duration

	// CPUSpread is the most the hottest CPU may move within a window.
	CPUSpread float64

	// InletSpread is the most the inlet may move within a window.
	InletSpread float64

	// WattsSpread is the most the power may move within a window, as a
	// share of its mean.
	WattsSpread float64
}

// span is a window being collected.
type span struct {
	// fanSince is when its fan speed began.
	fanSince time.Time
	// ticks are its ticks.
	ticks []Tick
}

// Steady finds the windows where the fan speed held and the readings
// settled. A window starts once the readings have had time to settle after
// a fan change. A gap ends it. So does a fan change or readings that move
// too far.
//
// Parameters:
//   - ticks: the ticks, in any order.
//   - rules: when readings have settled.
//
// Returns:
//   - []Window: the windows, oldest first.
func Steady(ticks []Tick, rules *SteadyRules) []Window {
	sorted := slices.Clone(ticks)
	slices.SortFunc(sorted, func(a, b Tick) int { return a.Time.Compare(b.Time) })

	var (
		windows []Window
		current span
	)

	for i, tick := range sorted {
		restart := i == 0 || tick.Fan != sorted[i-1].Fan || tick.Time.Sub(sorted[i-1].Time) > rules.Gap
		if restart {
			windows = current.close(windows, rules)
			current = span{ticks: nil, fanSince: tick.Time}
		}

		if tick.Time.Sub(current.fanSince) < rules.Settle {
			continue
		}

		if !current.fits(tick, rules) {
			windows = current.close(windows, rules)
			current = span{ticks: nil, fanSince: current.fanSince}
		}

		current.ticks = append(current.ticks, tick)
	}

	return current.close(windows, rules)
}

// close adds the span as a window when it lasted long enough.
//
// Parameters:
//   - windows: the windows so far.
//   - rules: when readings have settled.
//
// Returns:
//   - []Window: the windows, with the span's when it counts.
func (s *span) close(windows []Window, rules *SteadyRules) []Window {
	if len(s.ticks) < 2 || s.ticks[len(s.ticks)-1].Time.Sub(s.ticks[0].Time) < rules.Duration {
		return windows
	}

	window := Window{
		Start: s.ticks[0].Time, End: s.ticks[len(s.ticks)-1].Time, CPU: 0, Inlet: 0, Watts: 0, Control: 0,
		Fan: s.ticks[0].Fan,
	}

	for _, tick := range s.ticks {
		window.CPU += tick.CPU
		window.Inlet += tick.Inlet
		window.Watts += tick.Watts
		window.Control += tick.Control
	}

	count := float64(len(s.ticks))

	window.CPU, window.Inlet, window.Watts, window.Control = window.CPU/count, window.Inlet/count,
		window.Watts/count, window.Control/count

	return append(windows, window)
}

// fits reports whether a tick keeps the span's readings within the rules.
//
// Parameters:
//   - tick: the tick.
//   - rules: when readings have settled.
//
// Returns:
//   - bool: true when the readings stay settled with it.
func (s *span) fits(tick Tick, rules *SteadyRules) bool {
	if len(s.ticks) == 0 {
		return true
	}

	cpuLow, cpuHigh := tick.CPU, tick.CPU
	inletLow, inletHigh := tick.Inlet, tick.Inlet
	wattsLow, wattsHigh, wattsSum := tick.Watts, tick.Watts, tick.Watts

	for _, held := range s.ticks {
		cpuLow, cpuHigh = min(cpuLow, held.CPU), max(cpuHigh, held.CPU)
		inletLow, inletHigh = min(inletLow, held.Inlet), max(inletHigh, held.Inlet)
		wattsLow, wattsHigh = min(wattsLow, held.Watts), max(wattsHigh, held.Watts)

		wattsSum += held.Watts
	}

	wattsMean := wattsSum / float64(len(s.ticks)+1)

	return cpuHigh-cpuLow <= rules.CPUSpread && inletHigh-inletLow <= rules.InletSpread &&
		wattsHigh-wattsLow <= rules.WattsSpread*wattsMean
}
