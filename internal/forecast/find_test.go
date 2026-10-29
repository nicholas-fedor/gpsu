// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package forecast

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// load is extra power on some days from a time of day.
type load struct {
	// days are the days it runs, counted from the first.
	days []int

	// start is its time of day in UTC.
	start time.Duration

	// length is how long it runs.
	length time.Duration

	// watts is how much it adds.
	watts float64
}

// readingsOf returns readings 5 s apart over whole days at 175 W with a
// wobble of ±3 W, plus each load.
//
// Parameters:
//   - days: how many days.
//   - loads: the extra power.
//
// Returns:
//   - []Reading: the readings.
func readingsOf(days int, loads ...load) []Reading {
	first := time.Date(2026, time.October, 20, 0, 0, 0, 0, time.UTC)
	readings := make([]Reading, 0, days*int(day/(5*time.Second)))

	for at := first; at.Before(first.Add(time.Duration(days) * day)); at = at.Add(5 * time.Second) {
		watts := 175 + 3*math.Sin(float64(at.Unix())/37)
		dayIndex := int(at.Sub(first) / day)
		clock := at.Sub(first.Add(time.Duration(dayIndex) * day))

		for _, extra := range loads {
			for _, runs := range extra.days {
				// A load that starts late in the day runs into the next one.
				for _, shift := range []int{0, 1} {
					if runs+shift == dayIndex {
						from := extra.start - time.Duration(shift)*day
						if clock >= from && clock < from+extra.length {
							watts += extra.watts
						}
					}
				}
			}
		}

		readings = append(readings, Reading{Time: at, Watts: watts})
	}

	return readings
}

// TestFind covers finding recurring load in a week of readings.
//   - A noon job on every day is found with its length and rise.
//   - A job that runs across midnight is found at its start.
//   - A job on two days is too rare.
//   - So is a job on three of seven days, fewer than half.
//   - A daily spike of one minute is too short to count.
//   - A rise of 10 W is too small.
func TestFind(t *testing.T) {
	t.Parallel()

	every := []int{0, 1, 2, 3, 4, 5, 6}
	readings := readingsOf(7,
		load{days: every, start: 12 * time.Hour, length: 8 * time.Minute, watts: 40},
		load{days: every, start: 23*time.Hour + 58*time.Minute, length: 6 * time.Minute, watts: 30},
		load{days: []int{1, 4}, start: 6 * time.Hour, length: 10 * time.Minute, watts: 50},
		load{days: []int{0, 2, 5}, start: 9 * time.Hour, length: 10 * time.Minute, watts: 50},
		load{days: every, start: 15 * time.Hour, length: time.Minute, watts: 80},
		load{days: every, start: 18 * time.Hour, length: 10 * time.Minute, watts: 10},
	)

	found := Find(readings)
	require.Len(t, found.Events, 2)

	noon, midnight := found.Events[0], found.Events[1]
	assert.InDelta(t, (12 * time.Hour).Seconds(), noon.Start.Seconds(), 10)
	assert.InDelta(t, (8 * time.Minute).Seconds(), noon.Length.Seconds(), 10)
	assert.InDelta(t, 40, noon.Rise, 2)
	assert.Equal(t, 7, noon.Days)

	assert.InDelta(t, (23*time.Hour + 58*time.Minute).Seconds(), midnight.Start.Seconds(), 10)
	assert.InDelta(t, 30, midnight.Rise, 2)
	assert.GreaterOrEqual(t, midnight.Days, 6, "the first day has no evening before it")
}

// TestFindTooLittle covers readings that can find nothing: none, too few
// for a baseline, and a day without load.
func TestFindTooLittle(t *testing.T) {
	t.Parallel()

	assert.Empty(t, Find(nil).Events)
	assert.Empty(t, Find(readingsOf(1)[:5]).Events)
	assert.Empty(t, Find(readingsOf(1)).Events)
}

// TestGroupsAcrossMidnight covers starts on both sides of midnight. They join
// one group in time order. Starts farther apart stay apart.
func TestGroupsAcrossMidnight(t *testing.T) {
	t.Parallel()

	at := func(day int, clock time.Duration) start {
		return start{at: time.Date(2026, time.October, day, 0, 0, 0, 0, time.UTC).Add(clock), length: 0, rise: 0}
	}

	groups := groupsOf([]start{
		at(20, time.Minute), at(21, 23*time.Hour+59*time.Minute), at(22, 2*time.Minute), at(22, 6*time.Hour),
	})

	require.Len(t, groups, 2)
	assert.Len(t, groups[0], 3)
	assert.Equal(t, 23*time.Hour+59*time.Minute, timeOfDay(groups[0][0].at), "the group starts before midnight")
	assert.Len(t, groups[1], 1)
}

// TestMedian covers the median of odd, even, and empty sets.
func TestMedian(t *testing.T) {
	t.Parallel()

	assert.InDelta(t, 2.0, median([]float64{3, 1, 2}), 1e-9)
	assert.InDelta(t, 2.5, median([]float64{4, 1, 3, 2}), 1e-9)
	assert.True(t, math.IsNaN(median(nil)))
}
