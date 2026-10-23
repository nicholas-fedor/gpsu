// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package learn

import (
	"cmp"
	"slices"
)

// Model is the thermal resistance at each fan speed seen often enough. The
// hottest CPU in steady state is the inlet plus the power times it.
type Model struct {
	// bins are the fitted fan speeds in slowest-first order.
	bins []bin
}

// bin is the resistance at one fan speed.
type bin struct {
	// fan is the fan speed in percent.
	fan float64

	// resistance is the CPU's rise above the inlet per watt.
	resistance float64

	// weight counts the windows behind it.
	weight float64
}

// pool is a run of bins pooled to one resistance.
type pool struct {
	// resistance is the run's weighted resistance.
	resistance float64

	// weight counts the windows behind it.
	weight float64

	// count counts its bins.
	count int
}

// halves splits a sorted list at its middle.
const halves = 2

// Fit fits the thermal resistance at each fan speed that at least
// minWindows windows held. The resistance is kept from rising as the fans
// speed up. More air never warms a CPU.
//
// Parameters:
//   - windows: the steady windows.
//   - minWindows: the fewest windows a fan speed needs.
//
// Returns:
//   - Model: the model. It knows no fan speed when nothing qualifies.
func Fit(windows []Window, minWindows int) Model {
	byFan := map[float64][]float64{}

	for _, window := range windows {
		if window.Watts <= 0 || window.CPU <= window.Inlet {
			continue
		}

		byFan[window.Fan] = append(byFan[window.Fan], (window.CPU-window.Inlet)/window.Watts)
	}

	var bins []bin

	for fan, resistances := range byFan {
		if len(resistances) >= minWindows {
			bins = append(bins, bin{fan: fan, resistance: median(resistances), weight: float64(len(resistances))})
		}
	}

	slices.SortFunc(bins, func(a, b bin) int { return cmp.Compare(a.fan, b.fan) })

	return Model{bins: nonIncreasing(bins)}
}

// Range returns the slowest and fastest fan speeds the model knows.
//
// Returns:
//   - slowest: the slowest, in percent.
//   - fastest: the fastest, in percent.
//   - ok: false when the model knows no fan speed.
//
//nolint:nonamedreturns // Same-type returns need names.
func (m Model) Range() (slowest, fastest float64, ok bool) {
	if len(m.bins) == 0 {
		return 0, 0, false
	}

	return m.bins[0].fan, m.bins[len(m.bins)-1].fan, true
}

// Resistance returns the resistance at a fan speed. It interpolates between
// the speeds the model knows. It never guesses past them.
//
// Parameters:
//   - fan: the fan speed in percent.
//
// Returns:
//   - float64: the CPU's rise above the inlet per watt.
//   - bool: false outside the speeds the model knows.
func (m Model) Resistance(fan float64) (float64, bool) {
	slowest, fastest, ok := m.Range()
	if !ok || fan < slowest || fan > fastest {
		return 0, false
	}

	for i := 1; i < len(m.bins); i++ {
		low, high := m.bins[i-1], m.bins[i]
		if fan <= high.fan {
			share := (fan - low.fan) / (high.fan - low.fan)

			return low.resistance + share*(high.resistance-low.resistance), true
		}
	}

	return m.bins[0].resistance, true
}

// median returns the middle of values. It sorts values in place.
//
// Parameters:
//   - values: the values. There is at least one.
//
// Returns:
//   - float64: the median.
func median(values []float64) float64 {
	slices.Sort(values)

	middle := len(values) / halves
	if len(values)%halves == 1 {
		return values[middle]
	}

	return (values[middle-1] + values[middle]) / halves
}

// nonIncreasing pools adjacent bins whose resistance rises with the fan
// speed until none rises. It weights each bin by its windows. It is the pool
// adjacent violators algorithm.
//
// Parameters:
//   - bins: the bins in slowest-first order.
//
// Returns:
//   - []bin: the bins. Each has a resistance no higher than the one before.
func nonIncreasing(bins []bin) []bin {
	var blocks []pool

	for _, each := range bins {
		blocks = append(blocks, pool{resistance: each.resistance, weight: each.weight, count: 1})

		for len(blocks) > 1 && blocks[len(blocks)-1].resistance > blocks[len(blocks)-2].resistance {
			last, before := blocks[len(blocks)-1], blocks[len(blocks)-2]
			weight := last.weight + before.weight

			blocks = append(blocks[:len(blocks)-2], pool{
				resistance: (last.resistance*last.weight + before.resistance*before.weight) / weight,
				weight:     weight, count: last.count + before.count,
			})
		}
	}

	fitted := slices.Clone(bins)
	at := 0

	for _, pooled := range blocks {
		for range pooled.count {
			fitted[at].resistance = pooled.resistance
			at++
		}
	}

	return fitted
}
