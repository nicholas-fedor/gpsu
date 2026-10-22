// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/util"
)

// Run makes a scheduled backup every day at a time of day until ctx ends. A
// backup that fails is logged and passed to [Config.Failed]. The next day
// tries again.
//
// Parameters:
//   - ctx: ends the schedule.
//   - hour: the hour of the daily backup.
//   - minute: its minute.
//   - location: the time zone the time of day is in.
func (s *Service) Run(ctx context.Context, hour, minute int, location *time.Location) {
	util.Daily(ctx, s.cfg.Now, hour, minute, location, func(ctx context.Context) {
		_, err := s.Create(ctx, KindScheduled)
		if err != nil {
			s.cfg.Log.Warn(ctx, "A scheduled backup failed", keyError, err)

			if s.cfg.Failed != nil {
				s.cfg.Failed(err)
			}
		}
	})
}
