// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package pages

import (
	"errors"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/charts"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/overview"
)

// overview draws the Overview with the dashboard a request names. Without one,
// it draws the caller's start dashboard, or else their first.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a dashboard the caller cannot see, or a failed query.
func (s *Pages) overview(c fiber.Ctx) error {
	view, err := s.pageOf(c, "Overview", "overview")
	if err != nil {
		return err
	}

	caller := boardCaller(c)

	list, err := s.deps.Dashboards.List(c.Context(), caller)
	if err != nil {
		return boardError(err)
	}

	wanted := c.Params("id", view.preferences.StartDashboard)

	current, err := s.deps.Dashboards.Get(c.Context(), caller, wanted)
	if c.Params("id") == "" && err != nil {
		current, err = list[0], nil
	}

	if err != nil {
		return boardError(err)
	}

	board, err := s.board(c, &view, list, &current)
	if err != nil {
		return err
	}

	return render(c, view.shell, overview.Page(board))
}

// board builds the drawn dashboard with its tabs and the widgets the caller
// may see. It names the owner when the dashboard is someone else's shared one.
//
// Parameters:
//   - c: the request.
//   - view: the page.
//   - list: the dashboards the caller may see.
//   - current: the dashboard to draw.
//
// Returns:
//   - overview.View: the dashboard.
//   - error: a failed query.
func (s *Pages) board(
	c fiber.Ctx, view *page, list []dashboards.Dashboard, current *dashboards.Dashboard,
) (overview.View, error) {
	board := overview.View{
		Name: current.Name, SharedBy: "", Tabs: make([]overview.Tab, 0, len(list)),
		Widgets: make([]overview.Widget, 0, len(current.Layout.Widgets)), Hidden: 0,
	}

	for _, dashboard := range list {
		board.Tabs = append(board.Tabs, overview.Tab{
			ID: dashboard.ID, Name: dashboard.Name, Active: dashboard.ID == current.ID, Shared: dashboard.Shared,
		})
	}

	if current.Owner != "" && current.Owner != view.caller.User.Subject && !current.Editable {
		board.SharedBy = current.Owner

		owner, err := s.deps.Users.Get(c.Context(), current.Owner)
		if err == nil {
			board.SharedBy = owner.Name
		}
	}

	builder := widgetBuilder{
		app: s, catalogs: make(map[string][]charts.SeriesInfo), location: locationOf(view.preferences),
		preferences: view.preferences, policy: view.caller.Access, now: s.now(),
	}

	for i := range current.Layout.Widgets {
		widget, visible, err := builder.build(c.Context(), &current.Layout.Widgets[i])
		if err != nil {
			return overview.View{}, err
		}

		if visible {
			board.Widgets = append(board.Widgets, widget)
		} else {
			board.Hidden++
		}
	}

	return board, nil
}

// locationOf returns the time zone a user sees times in: theirs, or the
// server's when they follow their browser or name one that no longer loads.
//
// Parameters:
//   - preferences: the user's preferences.
//
// Returns:
//   - *[time.Location]: the time zone.
func locationOf(preferences users.Preferences) *time.Location {
	if preferences.TimeZone == "" {
		return time.Local
	}

	location, err := time.LoadLocation(preferences.TimeZone)
	if err != nil {
		return time.Local
	}

	return location
}

// boardCaller returns the request's user as the dashboards see them.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - dashboards.Caller: the user.
func boardCaller(c fiber.Ctx) dashboards.Caller {
	caller := authz.CallerOf(c)

	return dashboards.Caller{Access: caller.Access, Subject: caller.User.Subject}
}

// boardError maps a failure to draw a dashboard to its response: a 404 for
// one the caller cannot see.
//
// Parameters:
//   - err: the failure.
//
// Returns:
//   - error: the response's error.
func boardError(err error) error {
	if errors.Is(err, dashboards.ErrNotFound) {
		return fiber.ErrNotFound
	}

	return fmt.Errorf("draw dashboard: %w", err)
}
