// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"errors"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/util"
)

// Run makes a scheduled backup each day at the plan's time of day until ctx
// ends. A new plan applies at once. A backup that fails is logged and passed
// to [Config.Failed]. The next day tries again. A plan that cannot be read
// is logged, and the default plan applies until it reads.
//
// Parameters:
//   - ctx: ends the schedule.
//   - location: the time zone the time of day is in.
func (s *Service) Run(ctx context.Context, location *time.Location) {
	when := func() (util.TimeOfDay, bool) {
		plan, err := s.cfg.Plans.Plan(ctx)
		if err != nil {
			s.cfg.Log.Warn(ctx, "Reading the backup plan failed. The default plan applies", keyError, err)

			plan = DefaultPlan()
		}

		return plan.At, plan.Daily
	}

	util.Daily(ctx, s.cfg.Now, location, when, s.cfg.Plans.Changed(), func(ctx context.Context) {
		_, err := s.Create(ctx, KindScheduled)
		if err == nil {
			return
		}

		// A failure to write is already logged.
		if !errors.Is(err, ErrNotWritten) {
			s.cfg.Log.Warn(ctx, "A scheduled backup failed", keyError, err)
		}

		if s.cfg.Failed != nil {
			s.cfg.Failed(err)
		}
	})
}
