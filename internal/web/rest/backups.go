// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/backup"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
)

// BackupPlans keeps when the daily backup runs and how many backups stay.
// [backup.Planner] implements it.
type BackupPlans interface {
	// Plan returns the plan in force.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - backup.Plan: the plan.
	//   - error: a failed query.
	Plan(ctx context.Context) (backup.Plan, error)

	// Save replaces the plan.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin's subject.
	//   - plan: the plan.
	//
	// Returns:
	//   - error: [backup.ErrInvalidPlan], or a failed statement.
	Save(ctx context.Context, actor string, plan backup.Plan) error
}

// registerBackupPlan installs the routes of the backup plan.
//
// Parameters:
//   - v1: the group the routes go under.
func (s *API) registerBackupPlan(v1 fiber.Router) {
	if s.deps.BackupPlans == nil {
		return
	}

	admin := authz.RequireRole(auth.RoleAdmin)
	v1.Get("/settings/backups", admin, s.getBackupPlan)
	v1.Put("/settings/backups", admin, s.putBackupPlan)
}

// getBackupPlan serves the plan in force.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query.
func (s *API) getBackupPlan(c fiber.Ctx) error {
	plan, err := s.deps.BackupPlans.Plan(c.Context())
	if err != nil {
		return fmt.Errorf("read the backup plan: %w", err)
	}

	return c.JSON(plan)
}

// putBackupPlan replaces the plan from the request body.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400 for a plan that does not read or that an admin may not
//     set, or a failed statement.
func (s *API) putBackupPlan(c fiber.Ctx) error {
	var plan backup.Plan

	err := decodeStrict(c.Body(), &plan)
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest,
			`the body must be a backup plan with a time of day such as "03:00"`)
	}

	err = s.deps.BackupPlans.Save(c.Context(), authz.CallerOf(c).User.Subject, plan)
	if errors.Is(err, backup.ErrInvalidPlan) {
		return fiber.NewError(fiber.StatusBadRequest,
			strings.TrimPrefix(err.Error(), backup.ErrInvalidPlan.Error()+": "))
	}

	if err != nil {
		return fmt.Errorf("save the backup plan: %w", err)
	}

	return c.JSON(plan)
}
