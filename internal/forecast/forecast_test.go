// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package forecast

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAt covers finding the occurrence whose window holds a time. A window
// opens the lead before an event starts and closes when it usually ends. A
// late event runs past midnight. The lead before an early event starts the
// evening before. A nil forecast expects nothing.
func TestAt(t *testing.T) {
	t.Parallel()

	noon := Event{Start: 12 * time.Hour, Length: 8 * time.Minute, Rise: 40, Days: 5}
	late := Event{Start: 23*time.Hour + 58*time.Minute, Length: 5 * time.Minute, Rise: 20, Days: 4}
	early := Event{Start: 30 * time.Second, Length: time.Minute, Rise: 25, Days: 3}
	daytime := &Forecast{Events: []Event{noon, late}}
	morning := &Forecast{Events: []Event{early}}
	date := func(day int, clock time.Duration) time.Time {
		return time.Date(2026, time.October, day, 0, 0, 0, 0, time.UTC).Add(clock)
	}

	for _, tc := range []struct {
		at       time.Time
		start    time.Time
		forecast *Forecast
		name     string
		event    Event
		found    bool
	}{
		{name: "before the lead", forecast: daytime, at: date(28, 12*time.Hour-61*time.Second), found: false},
		{
			name: "in the lead", forecast: daytime, at: date(28, 12*time.Hour-time.Minute), start: date(28, 12*time.Hour),
			event: noon, found: true,
		},
		{
			name: "running", forecast: daytime, at: date(28, 12*time.Hour+7*time.Minute), start: date(28, 12*time.Hour),
			event: noon, found: true,
		},
		{name: "ended", forecast: daytime, at: date(28, 12*time.Hour+8*time.Minute), found: false},
		{
			name: "past midnight", forecast: daytime, at: date(29, 2*time.Minute),
			start: date(28, 23*time.Hour+58*time.Minute), event: late, found: true,
		},
		{
			name: "lead the evening before", forecast: morning, at: date(28, 23*time.Hour+59*time.Minute+45*time.Second),
			start: date(29, 30*time.Second), event: early, found: true,
		},
	} {
		occurrence, found := tc.forecast.At(tc.at, time.Minute)
		require.Equal(t, tc.found, found, tc.name)

		if found {
			assert.Equal(t, tc.start, occurrence.Start, tc.name)
			assert.Equal(t, tc.event, occurrence.Event, tc.name)
		}
	}

	today, _ := daytime.At(date(28, 12*time.Hour), 0)
	tomorrow, _ := daytime.At(date(29, 12*time.Hour), 0)
	later, _ := daytime.At(date(28, 23*time.Hour+58*time.Minute), 0)
	assert.Equal(t, today.Index+1, tomorrow.Index, "the same event on the next day")
	assert.Equal(t, today.Index+1, later.Index, "the next event on the same day")

	var none *Forecast

	_, found := none.At(date(28, 12*time.Hour), time.Minute)
	assert.False(t, found)
}
