// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package forecast

import "time"

// Reading is one power reading.
type Reading struct {
	// Time is when it was read.
	Time time.Time

	// Watts is the server's power draw.
	Watts float64
}

// Event is load that starts at the same time each day.
type Event struct {
	// Start is when it starts, as time since midnight UTC.
	Start time.Duration

	// Length is how long it usually lasts.
	Length time.Duration

	// Rise is how many watts it usually adds to the power before it.
	Rise float64

	// Days counts the days it started at that time.
	Days int
}

// Forecast is the load a server is expected to see each day.
type Forecast struct {
	// Events are in order of their start.
	Events []Event
}

// Occurrence is one day's start of an event.
type Occurrence struct {
	// Start is when it starts.
	Start time.Time

	// Event is the event.
	Event Event

	// Index numbers the occurrence. The same event on consecutive days, and
	// consecutive events on one day, differ by one. Alternating on its
	// parity therefore varies both the day and the time of day.
	Index int64
}

// day is the length of a day.
const day = 24 * time.Hour

// At returns the occurrence whose window holds a time. A window opens lead
// before its event starts and closes when the event usually ends.
//
// Parameters:
//   - at: the time.
//   - lead: how long before the start the window opens.
//
// Returns:
//   - Occurrence: the occurrence.
//   - bool: false when no window holds at.
func (f *Forecast) At(at time.Time, lead time.Duration) (Occurrence, bool) {
	if f == nil {
		return Occurrence{}, false
	}

	midnight := at.UTC().Truncate(day)

	// An event late in one day can still run after midnight. Lead before an
	// early event can start the evening before.
	for _, offset := range []time.Duration{-day, 0, day} {
		for slot, event := range f.Events {
			start := midnight.Add(offset + event.Start)
			if !at.Before(start.Add(-lead)) && at.Before(start.Add(event.Length)) {
				return Occurrence{
					Start: start, Event: event, Index: start.Unix()/int64(day/time.Second) + int64(slot),
				}, true
			}
		}
	}

	return Occurrence{}, false
}
