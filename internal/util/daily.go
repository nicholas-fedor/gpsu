// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package util

import (
	"context"
	"time"
)

// Daily runs a job every day at a time of day until ctx ends.
//
// Parameters:
//   - ctx: ends the schedule.
//   - now: returns the current time.
//   - hour: the hour of the job.
//   - minute: its minute.
//   - location: the time zone the time of day is in.
//   - job: the job.
func Daily(
	ctx context.Context, now func() time.Time, hour, minute int, location *time.Location,
	job func(ctx context.Context),
) {
	for {
		current := now()
		timer := time.NewTimer(NextDaily(current, hour, minute, location).Sub(current))

		select {
		case <-ctx.Done():
			timer.Stop()

			return
		case <-timer.C:
		}

		job(ctx)
	}
}

// NextDaily returns the next time of day after now.
//
// Parameters:
//   - now: the current time.
//   - hour: the hour.
//   - minute: the minute.
//   - location: the time zone the time of day is in.
//
// Returns:
//   - [time.Time]: the next time of day.
func NextDaily(now time.Time, hour, minute int, location *time.Location) time.Time {
	local := now.In(location)
	next := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, location)

	if !next.After(now) {
		next = next.AddDate(0, 0, 1)
	}

	return next
}
