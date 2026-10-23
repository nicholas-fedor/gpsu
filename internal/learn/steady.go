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

	// CPU is the hottest CPU in degrees Celsius.
	CPU float64

	// Inlet is the inlet temperature in degrees Celsius.
	Inlet float64

	// Watts is the system power.
	Watts float64

	// Control is the control temperature the curve was read at.
	Control float64

	// Fan is the fan speed gpsu set in percent.
	Fan float64
}

// Window is a stretch of ticks with one fan speed and settled readings.
type Window struct {
	// Start is its first tick's time.
	Start time.Time

	// End is its last tick's time.
	End time.Time

	// CPU is the hottest CPU's mean in degrees Celsius.
	CPU float64

	// Inlet is the inlet's mean in degrees Celsius.
	Inlet float64

	// Watts is the power's mean.
	Watts float64

	// Control is the control temperature's mean.
	Control float64

	// Fan is the fan speed in percent.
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

	// WattsSpread is the most the power may move within a window as a
	// share of its mean.
	WattsSpread float64
}

// span is a window being collected. It keeps the range of its readings as
// it grows. That way a long one costs no more per tick than a short one.
type span struct {
	// fanSince is when its fan speed began.
	fanSince time.Time

	// ticks are its ticks.
	ticks []Tick

	// cpu is the hottest CPU's range.
	cpu extent

	// inlet is the inlet's range.
	inlet extent

	// watts is the power's range.
	watts extent

	// wattsSum is the power's sum.
	wattsSum float64
}

// extent is the lowest and highest of a reading.
type extent struct {
	// low is the lowest.
	low float64

	// high is the highest.
	high float64
}

// Steady finds the windows where the fan speed held and the readings
// settled. A window starts once the readings have had time to settle after
// a fan change. A gap ends it. So does a fan change or readings that move
// too far.
//
// Parameters:
//   - ticks: the ticks in any order.
//   - rules: when readings have settled.
//
// Returns:
//   - []Window: the windows in oldest-first order.
func Steady(ticks []Tick, rules *SteadyRules) []Window {
	sorted := slices.Clone(ticks)
	slices.SortFunc(sorted, func(a, b Tick) int { return a.Time.Compare(b.Time) })

	var windows []Window

	current := newSpan(time.Time{})

	for i, tick := range sorted {
		restart := i == 0 || tick.Fan != sorted[i-1].Fan || tick.Time.Sub(sorted[i-1].Time) > rules.Gap
		if restart {
			windows = current.close(windows, rules)
			current = newSpan(tick.Time)
		}

		if tick.Time.Sub(current.fanSince) < rules.Settle {
			continue
		}

		if !current.fits(tick, rules) {
			windows = current.close(windows, rules)
			current = newSpan(current.fanSince)
		}

		current.add(tick)
	}

	return current.close(windows, rules)
}

// add adds a tick to the span.
//
// Parameters:
//   - tick: the tick.
func (s *span) add(tick Tick) {
	s.cpu, s.inlet, s.watts = s.cpu.with(tick.CPU, len(s.ticks)), s.inlet.with(tick.Inlet, len(s.ticks)),
		s.watts.with(tick.Watts, len(s.ticks))

	s.wattsSum += tick.Watts

	s.ticks = append(s.ticks, tick)
}

// close adds the span as a window when it lasted long enough.
//
// Parameters:
//   - windows: the windows so far.
//   - rules: when readings have settled.
//
// Returns:
//   - []Window: the windows. They include the span's when it counts.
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

	cpu, inlet, watts := s.cpu.with(tick.CPU, 1), s.inlet.with(tick.Inlet, 1), s.watts.with(tick.Watts, 1)
	wattsMean := (s.wattsSum + tick.Watts) / float64(len(s.ticks)+1)

	return cpu.high-cpu.low <= rules.CPUSpread && inlet.high-inlet.low <= rules.InletSpread &&
		watts.high-watts.low <= rules.WattsSpread*wattsMean
}

// newSpan returns an empty span whose fan speed began at a time.
//
// Parameters:
//   - fanSince: when the fan speed began.
//
// Returns:
//   - span: the span.
func newSpan(fanSince time.Time) span {
	return span{
		fanSince: fanSince, ticks: nil, cpu: extent{low: 0, high: 0}, inlet: extent{low: 0, high: 0},
		watts: extent{low: 0, high: 0}, wattsSum: 0,
	}
}

// with returns the extent widened to a value. An empty extent is just the
// value.
//
// Parameters:
//   - value: the value.
//   - count: how many values the extent holds.
//
// Returns:
//   - extent: the widened extent.
func (e extent) with(value float64, count int) extent {
	if count == 0 {
		return extent{low: value, high: value}
	}

	return extent{low: min(e.low, value), high: max(e.high, value)}
}
