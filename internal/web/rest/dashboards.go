// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
)

// Dashboards keeps the dashboards users build.
type Dashboards interface {
	// Create saves a new dashboard.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - caller: the user.
	//   - draft: the dashboard.
	//
	// Returns:
	//   - dashboards.Dashboard: the saved dashboard.
	//   - error: [dashboards.ErrForbidden], [dashboards.ErrInvalid],
	//     [dashboards.ErrTooMany], or a failed statement.
	Create(ctx context.Context, caller dashboards.Caller, draft dashboards.Draft) (dashboards.Dashboard, error)

	// Delete deletes a dashboard.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - caller: the user.
	//   - id: the dashboard.
	//
	// Returns:
	//   - error: [dashboards.ErrNotFound], [dashboards.ErrForbidden], or a
	//     failed statement.
	Delete(ctx context.Context, caller dashboards.Caller, id string) error

	// SaveSite replaces how the site offers dashboards to everyone.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - site: the new choices.
	//
	// Returns:
	//   - error: [dashboards.ErrInvalidSite], or a failed statement.
	SaveSite(ctx context.Context, actor string, site dashboards.Site) error

	// Site returns how the site offers dashboards to everyone.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - dashboards.Site: the choices.
	//   - error: a failed query.
	Site(ctx context.Context) (dashboards.Site, error)

	// Get returns a dashboard the caller may see.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - caller: the user.
	//   - id: the dashboard.
	//
	// Returns:
	//   - dashboards.Dashboard: the dashboard.
	//   - error: [dashboards.ErrNotFound], or a failed query.
	Get(ctx context.Context, caller dashboards.Caller, id string) (dashboards.Dashboard, error)

	// List returns the dashboards the caller may see.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - caller: the user.
	//
	// Returns:
	//   - []dashboards.Dashboard: the dashboards.
	//   - error: a failed query.
	List(ctx context.Context, caller dashboards.Caller) ([]dashboards.Dashboard, error)

	// Update replaces a dashboard.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - caller: the user.
	//   - id: the dashboard.
	//   - draft: its new name, sharing, and layout.
	//
	// Returns:
	//   - dashboards.Dashboard: the saved dashboard.
	//   - error: [dashboards.ErrNotFound], [dashboards.ErrForbidden],
	//     [dashboards.ErrInvalid], or a failed statement.
	Update(ctx context.Context, caller dashboards.Caller, id string, draft dashboards.Draft) (
		dashboards.Dashboard, error)
}

// errBadDashboard is a dashboard body that cannot be read.
var errBadDashboard = fiber.NewError(fiber.StatusBadRequest,
	`the body must be {"name": "...", "shared": false, "layout": {"widgets": [...]}}`)

// createDashboard saves a new dashboard from the request body.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400 or 403 for a dashboard that cannot be saved, or a failed
//     statement.
func (s *API) createDashboard(c fiber.Ctx) error {
	var draft dashboards.Draft

	err := decodeStrict(c.Body(), &draft)
	if err != nil {
		return errBadDashboard
	}

	dashboard, err := s.deps.Dashboards.Create(c.Context(), dashboardCaller(c), draft)
	if err != nil {
		return dashboardError(err)
	}

	return c.Status(fiber.StatusCreated).JSON(dashboard)
}

// deleteDashboard deletes a dashboard.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 or 404 for a dashboard the caller may not delete, or a
//     failed statement.
func (s *API) deleteDashboard(c fiber.Ctx) error {
	err := s.deps.Dashboards.Delete(c.Context(), dashboardCaller(c), c.Params("id"))
	if err != nil {
		return dashboardError(err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

// getDashboard serves a dashboard.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a dashboard the caller cannot see, or a failed query.
func (s *API) getDashboard(c fiber.Ctx) error {
	dashboard, err := s.deps.Dashboards.Get(c.Context(), dashboardCaller(c), c.Params("id"))
	if err != nil {
		return dashboardError(err)
	}

	return c.JSON(dashboard)
}

// listDashboards serves the dashboards the caller may see.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query.
func (s *API) listDashboards(c fiber.Ctx) error {
	list, err := s.deps.Dashboards.List(c.Context(), dashboardCaller(c))
	if err != nil {
		return fmt.Errorf("list dashboards: %w", err)
	}

	return c.JSON(list)
}

// updateDashboard replaces a dashboard from the request body.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400, 403, or 404 for a dashboard that cannot be saved, or a
//     failed statement.
func (s *API) updateDashboard(c fiber.Ctx) error {
	var draft dashboards.Draft

	err := decodeStrict(c.Body(), &draft)
	if err != nil {
		return errBadDashboard
	}

	dashboard, err := s.deps.Dashboards.Update(c.Context(), dashboardCaller(c), c.Params("id"), draft)
	if err != nil {
		return dashboardError(err)
	}

	return c.JSON(dashboard)
}

// getDashboardSite serves how the site offers dashboards to everyone.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query.
func (s *API) getDashboardSite(c fiber.Ctx) error {
	site, err := s.deps.Dashboards.Site(c.Context())
	if err != nil {
		return fmt.Errorf("read dashboard choices: %w", err)
	}

	return c.JSON(site)
}

// putDashboardSite replaces how the site offers dashboards to everyone from
// the request body.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400 for choices an admin may not save, or a failed
//     statement.
func (s *API) putDashboardSite(c fiber.Ctx) error {
	var site dashboards.Site

	err := decodeStrict(c.Body(), &site)
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "the body must be dashboard choices")
	}

	err = s.deps.Dashboards.SaveSite(c.Context(), authz.CallerOf(c).User.Subject, site)
	if errors.Is(err, dashboards.ErrInvalidSite) {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}

	if err != nil {
		return fmt.Errorf("save dashboard choices: %w", err)
	}

	return s.getDashboardSite(c)
}

// dashboardCaller returns the request's user as the dashboards see them.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - dashboards.Caller: the user.
func dashboardCaller(c fiber.Ctx) dashboards.Caller {
	caller := authz.CallerOf(c)

	return dashboards.Caller{Access: caller.Access, Subject: caller.User.Subject}
}

// dashboardError maps a dashboard failure to its response.
//
// Parameters:
//   - err: the failure.
//
// Returns:
//   - error: a 400, 403, 404, or 409, or the failure itself.
func dashboardError(err error) error {
	switch {
	case errors.Is(err, dashboards.ErrInvalid):
		return fiber.NewError(fiber.StatusBadRequest, messageOf(err))
	case errors.Is(err, dashboards.ErrForbidden):
		return authz.ErrForbidden
	case errors.Is(err, dashboards.ErrNotFound):
		return fiber.NewError(fiber.StatusNotFound, "dashboard not found")
	case errors.Is(err, dashboards.ErrTooMany):
		return fiber.NewError(fiber.StatusConflict, messageOf(err))
	default:
		return fmt.Errorf("dashboard: %w", err)
	}
}
