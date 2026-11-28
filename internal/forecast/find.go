// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package forecast

import (
	"cmp"
	"math"
	"slices"
	"sort"
	"time"
)

// start is one rise in power that counted as load starting.
type start struct {
	// at is when the power rose.
	at time.Time

	// length is how long the load lasted.
	length time.Duration

	// rise is the load's mean power above the power before it.
	rise float64
}

// What counts as load starting, and when load recurs.
const (
	// riseWatts is the smallest rise above the power before it that counts
	// as load starting.
	riseWatts = 20

	// holdWatts is how far above the power before it load must stay. It is
	// half the smallest rise.
	holdWatts = riseWatts / 2

	// baselineSpan is how far back the power before a rise is measured. Its
	// median ignores short spikes.
	baselineSpan = 10 * time.Minute

	// fewestBaseline is the fewest readings a baseline needs.
	fewestBaseline = 10

	// confirmSpan is how long a rise must hold. Its mean over that time must
	// stay 10 W above the baseline.
	confirmSpan = 2 * time.Minute

	// endSpan is the span whose mean ends load. Load ends once that mean
	// falls back within 10 W of the baseline.
	endSpan = time.Minute

	// shortest is the shortest load that counts. Shorter load barely warms
	// a heatsink, whose time constant is about a minute and a half.
	shortest = 2 * time.Minute

	// longest is the longest load measured.
	longest = 2 * time.Hour

	// tolerance is how far apart in time of day two starts may be and still
	// belong to one event.
	tolerance = 5 * time.Minute

	// fewestDays is the fewest days an event must start on.
	fewestDays = 3

	// halves splits values to find their middle.
	halves = 2
)

// Find returns the events in readings. An event is load that started within
// a few minutes of the same time of day on at least three days. It must also
// have started on at least half of the days the readings cover.
//
// Parameters:
//   - readings: power readings in time order, usually a week of them.
//
// Returns:
//   - Forecast: the events in order of their start.
func Find(readings []Reading) Forecast {
	starts := startsOf(readings)

	covered := map[int64]bool{}
	for _, reading := range readings {
		covered[dayOf(reading.Time)] = true
	}

	events := []Event{}

	for _, group := range groupsOf(starts) {
		event, ok := eventOf(group, len(covered))
		if ok {
			events = append(events, event)
		}
	}

	slices.SortFunc(events, func(a, b Event) int { return cmp.Compare(a.Start, b.Start) })

	return Forecast{Events: events}
}

// startsOf finds each rise in power that counts as load starting. It measures
// how long each load lasted and how much it added. Load shorter than two
// minutes doesn't count.
//
// Parameters:
//   - readings: power readings in time order.
//
// Returns:
//   - []start: the starts in time order.
func startsOf(readings []Reading) []start {
	sums := make([]float64, 0, len(readings)+1)

	sums = append(sums, 0)

	for _, reading := range readings {
		sums = append(sums, sums[len(sums)-1]+reading.Watts)
	}

	baselines := baselinesOf(readings)
	starts := []start{}

	for first := 0; first < len(readings); first++ {
		base := baselines[first]
		if math.IsNaN(base) || readings[first].Watts < base+riseWatts {
			continue
		}

		confirmed, held := meanOver(readings, sums, first, confirmSpan)
		if !held || confirmed < base+holdWatts {
			continue
		}

		end := endOf(readings, sums, first, base)
		length := readings[end].Time.Sub(readings[first].Time)
		mean := (sums[end+1] - sums[first]) / float64(end+1-first)

		if length >= shortest {
			starts = append(starts, start{at: readings[first].Time, length: length, rise: mean - base})
		}

		first = end
	}

	return starts
}

// baselinesOf returns the power before each reading: the median of the
// readings in the span before it. Readings in the same minute share one
// baseline. A reading without enough readings before it gets NaN.
//
// Parameters:
//   - readings: power readings in time order.
//
// Returns:
//   - []float64: each reading's baseline, or NaN.
func baselinesOf(readings []Reading) []float64 {
	out := make([]float64, 0, len(readings))
	first, minute, base := 0, time.Time{}, math.NaN()
	window := make([]float64, 0, fewestBaseline)

	for _, reading := range readings {
		if at := reading.Time.Truncate(time.Minute); !at.Equal(minute) {
			minute = at

			for first < len(readings) && readings[first].Time.Before(at.Add(-baselineSpan)) {
				first++
			}

			window = window[:0]

			for i := first; i < len(readings) && readings[i].Time.Before(at); i++ {
				window = append(window, readings[i].Watts)
			}

			base = median(window)
			if len(window) < fewestBaseline {
				base = math.NaN()
			}
		}

		out = append(out, base)
	}

	return out
}

// endOf finds where load that started at a reading ends. The load ends in
// the first minute whose mean falls back near the baseline. It ends at that
// minute's last reading still above the baseline by half the smallest rise.
//
// Parameters:
//   - readings: power readings in time order.
//   - sums: their running sums.
//   - from: the reading where the load started.
//   - base: the power before it.
//
// Returns:
//   - int: the last reading of the load.
func endOf(readings []Reading, sums []float64, from int, base float64) int {
	limit := readings[from].Time.Add(longest)

	for next := from + 1; next < len(readings); next++ {
		if !readings[next].Time.Before(limit) {
			return next - 1
		}

		mean, ok := meanOver(readings, sums, next, endSpan)
		if !ok || mean >= base+holdWatts {
			continue
		}

		last := next - 1

		for i := next; i < len(readings) && readings[i].Time.Before(readings[next].Time.Add(endSpan)); i++ {
			if readings[i].Watts >= base+holdWatts {
				last = i
			}
		}

		return last
	}

	return len(readings) - 1
}

// meanOver returns the mean of the readings from one reading over a span.
//
// Parameters:
//   - readings: power readings in time order.
//   - sums: their running sums.
//   - from: the first reading.
//   - span: how far to look.
//
// Returns:
//   - float64: the mean.
//   - bool: false when the readings end before the span does.
func meanOver(readings []Reading, sums []float64, from int, span time.Duration) (float64, bool) {
	until := readings[from].Time.Add(span)
	end := from + sort.Search(len(readings)-from, func(i int) bool { return !readings[from+i].Time.Before(until) })

	if end >= len(readings) || end == from {
		return 0, false
	}

	return (sums[end] - sums[from]) / float64(end-from), true
}

// groupsOf groups starts by time of day. Starts within the tolerance of the
// next belong to one group. A group's span stays within twice the tolerance.
// Groups on either side of midnight join.
//
// Parameters:
//   - starts: the starts.
//
// Returns:
//   - [][]start: the groups. Each holds its starts in time-of-day order.
func groupsOf(starts []start) [][]start {
	ordered := slices.Clone(starts)
	slices.SortFunc(ordered, func(a, b start) int { return cmp.Compare(timeOfDay(a.at), timeOfDay(b.at)) })

	groups := [][]start{}

	for _, one := range ordered {
		last := len(groups) - 1
		if last >= 0 {
			group := groups[last]
			tod := timeOfDay(one.at)

			if tod-timeOfDay(group[len(group)-1].at) <= tolerance && tod-timeOfDay(group[0].at) <= 2*tolerance {
				groups[last] = append(group, one)

				continue
			}
		}

		groups = append(groups, []start{one})
	}

	if n := len(groups); n > 1 {
		head, tail := groups[0], groups[n-1]
		if timeOfDay(head[0].at)+day-timeOfDay(tail[len(tail)-1].at) <= tolerance {
			groups[0] = append(tail, head...)
			groups = groups[:n-1]
		}
	}

	return groups
}

// eventOf turns a group of starts into an event when it recurs often enough.
// Of several starts on one day, only the first counts.
//
// Parameters:
//   - group: the starts, in time-of-day order across midnight.
//   - days: how many days the readings cover.
//
// Returns:
//   - Event: the event.
//   - bool: false when it started on too few days.
func eventOf(group []start, days int) (Event, bool) {
	firsts := map[int64]start{}

	for _, one := range group {
		key := dayOf(one.at)
		if earlier, ok := firsts[key]; !ok || one.at.Before(earlier.at) {
			firsts[key] = one
		}
	}

	if len(firsts) < fewestDays || 2*len(firsts) < days {
		return Event{}, false
	}

	anchor := timeOfDay(group[0].at)
	offsets, lengths, rises := []float64{}, []float64{}, []float64{}

	for _, one := range firsts {
		// Measure each start from the group's first so a group across
		// midnight stays in order.
		offset := (timeOfDay(one.at) - anchor + day) % day

		offsets = append(offsets, float64(offset))
		lengths = append(lengths, float64(one.length))
		rises = append(rises, one.rise)
	}

	return Event{
		Start: (anchor + time.Duration(median(offsets))) % day, Length: time.Duration(median(lengths)),
		Rise: median(rises), Days: len(firsts),
	}, true
}

// median returns the middle of some values, or NaN for none.
//
// Parameters:
//   - values: the values. They are reordered.
//
// Returns:
//   - float64: the median.
func median(values []float64) float64 {
	if len(values) == 0 {
		return math.NaN()
	}

	slices.Sort(values)

	middle := len(values) / halves
	if len(values)%halves == 1 {
		return values[middle]
	}

	return (values[middle-1] + values[middle]) / halves
}

// timeOfDay returns a time's time since midnight UTC.
//
// Parameters:
//   - at: the time.
//
// Returns:
//   - [time.Duration]: the time of day.
func timeOfDay(at time.Time) time.Duration {
	return at.UTC().Sub(at.UTC().Truncate(day))
}

// dayOf numbers a time's UTC day.
//
// Parameters:
//   - at: the time.
//
// Returns:
//   - int64: the days since 1970-01-01.
func dayOf(at time.Time) int64 {
	return at.UTC().Unix() / int64(day/time.Second)
}
