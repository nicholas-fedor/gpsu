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
	"github.com/nicholas-fedor/gpsu/internal/retention"
	"github.com/nicholas-fedor/gpsu/internal/store"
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

// Retention keeps how long the history stays. [retention.Service]
// implements it.
type Retention interface {
	// Retention returns the retention in force.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - [store.Retention]: the retention.
	//   - error: a failed query.
	Retention(ctx context.Context) (store.Retention, error)

	// Save replaces the retention.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin's subject.
	//   - kept: the retention.
	//
	// Returns:
	//   - error: [retention.ErrInvalid], or a failed statement.
	Save(ctx context.Context, actor string, kept store.Retention) error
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

// registerRetention installs the routes of the history's retention.
//
// Parameters:
//   - v1: the group the routes go under.
func (s *API) registerRetention(v1 fiber.Router) {
	if s.deps.Retention == nil {
		return
	}

	admin := authz.RequireRole(auth.RoleAdmin)
	v1.Get("/settings/history", admin, s.getRetention)
	v1.Put("/settings/history", admin, s.putRetention)
}

// getRetention serves the retention in force.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query.
func (s *API) getRetention(c fiber.Ctx) error {
	kept, err := s.deps.Retention.Retention(c.Context())
	if err != nil {
		return fmt.Errorf("read the history retention: %w", err)
	}

	return c.JSON(retention.TextOf(kept))
}

// putRetention replaces the retention from the request body.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400 for a retention that does not read or that is not a
//     choice, or a failed statement.
func (s *API) putRetention(c fiber.Ctx) error {
	var text retention.Text

	err := decodeStrict(c.Body(), &text)
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "the body must be a history retention")
	}

	kept, err := text.Retention()
	if err == nil {
		err = s.deps.Retention.Save(c.Context(), authz.CallerOf(c).User.Subject, kept)
	}

	if errors.Is(err, retention.ErrInvalid) {
		return fiber.NewError(fiber.StatusBadRequest,
			strings.TrimPrefix(err.Error(), retention.ErrInvalid.Error()+": "))
	}

	if err != nil {
		return fmt.Errorf("save the history retention: %w", err)
	}

	return c.JSON(retention.TextOf(kept))
}
