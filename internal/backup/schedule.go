// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"time"
)

// Run makes a scheduled backup every day at a time of day until ctx ends. A
// backup that fails is logged, and the next day tries again.
//
// Parameters:
//   - ctx: ends the schedule.
//   - hour: the hour of the daily backup.
//   - minute: its minute.
//   - location: the time zone the time of day is in.
func (s *Service) Run(ctx context.Context, hour, minute int, location *time.Location) {
	for {
		now := s.cfg.Now()
		timer := time.NewTimer(nextRun(now, hour, minute, location).Sub(now))

		select {
		case <-ctx.Done():
			timer.Stop()

			return
		case <-timer.C:
		}

		_, err := s.Create(ctx, KindScheduled)
		if err != nil {
			s.cfg.Log.Warn(ctx, "A scheduled backup failed", keyError, err)
		}
	}
}

// nextRun returns the next time of day after now.
//
// Parameters:
//   - now: the current time.
//   - hour: the hour.
//   - minute: the minute.
//   - location: the time zone the time of day is in.
//
// Returns:
//   - [time.Time]: the next run.
func nextRun(now time.Time, hour, minute int, location *time.Location) time.Time {
	local := now.In(location)
	next := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, location)

	if !next.After(now) {
		next = next.AddDate(0, 0, 1)
	}

	return next
}
