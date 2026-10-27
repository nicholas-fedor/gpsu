// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package util

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// TimeOfDay is a time of day to the minute, such as 03:00. It reads and
// writes as text in that form.
type TimeOfDay struct {
	// Hour is the hour from 0 to 23.
	Hour int

	// Minute is the minute from 0 to 59.
	Minute int
}

// timeOfDayLayout is the layout of a time of day as text.
const timeOfDayLayout = "15:04"

// ErrTimeOfDay reports text that is not a time of day.
var ErrTimeOfDay = errors.New(`not a time of day such as "03:00"`)

// ParseTimeOfDay reads a time of day such as "03:00".
//
// Parameters:
//   - text: the time of day.
//
// Returns:
//   - TimeOfDay: the time of day.
//   - error: [ErrTimeOfDay] for text that is not one.
func ParseTimeOfDay(text string) (TimeOfDay, error) {
	clock, err := time.Parse(timeOfDayLayout, text)
	if err != nil {
		return TimeOfDay{}, fmt.Errorf("%w: %q", ErrTimeOfDay, text)
	}

	return TimeOfDay{Hour: clock.Hour(), Minute: clock.Minute()}, nil
}

// MarshalText writes the time of day such as "03:00".
//
// Returns:
//   - []byte: the text.
//   - error: always nil.
func (t TimeOfDay) MarshalText() ([]byte, error) {
	return []byte(t.String()), nil
}

// Next returns the next time it is this time of day after now.
//
// Parameters:
//   - now: the current time.
//   - location: the time zone the time of day is in.
//
// Returns:
//   - [time.Time]: the next time of day.
func (t TimeOfDay) Next(now time.Time, location *time.Location) time.Time {
	local := now.In(location)
	next := time.Date(local.Year(), local.Month(), local.Day(), t.Hour, t.Minute, 0, 0, location)

	if !next.After(now) {
		next = next.AddDate(0, 0, 1)
	}

	return next
}

// String returns the time of day such as "03:00".
//
// Returns:
//   - string: the text.
func (t TimeOfDay) String() string {
	return fmt.Sprintf("%02d:%02d", t.Hour, t.Minute)
}

// UnmarshalText reads a time of day such as "03:00".
//
// Parameters:
//   - text: the text.
//
// Returns:
//   - error: [ErrTimeOfDay] for text that is not a time of day.
func (t *TimeOfDay) UnmarshalText(text []byte) error {
	parsed, err := ParseTimeOfDay(string(text))
	if err != nil {
		return err
	}

	*t = parsed

	return nil
}

// Daily runs a job every day at a time of day until ctx ends. It asks when
// to run before each wait. A receive on changed ends the wait and asks again.
// The job then runs at the new time of day.
//
// Parameters:
//   - ctx: ends the schedule.
//   - now: returns the current time.
//   - location: the time zone the time of day is in.
//   - when: returns the time of day, and false while the job should not run.
//   - changed: tells of a new time of day, or is nil when it never changes.
//   - job: the job.
func Daily(
	ctx context.Context, now func() time.Time, location *time.Location, when func() (TimeOfDay, bool),
	changed <-chan struct{}, job func(ctx context.Context),
) {
	for {
		at, scheduled := when()

		// A nil channel never receives. The job then waits for a change.
		var due <-chan time.Time

		timer := time.NewTimer(time.Hour)
		timer.Stop()

		if scheduled {
			current := now()
			timer.Reset(at.Next(current, location).Sub(current))

			due = timer.C
		}

		select {
		case <-ctx.Done():
			timer.Stop()

			return
		case <-changed:
			timer.Stop()

			continue
		case <-due:
		}

		job(ctx)
	}
}
