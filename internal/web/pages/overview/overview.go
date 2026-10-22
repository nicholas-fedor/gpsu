// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/widgets"
	overviewUI "github.com/nicholas-fedor/gpsu/internal/web/ui/overview"
)

// Users reads other users' names.
type Users interface {
	// Get returns a user.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//
	// Returns:
	//   - users.User: the user.
	//   - error: [users.ErrNotFound], or a failed query.
	Get(ctx context.Context, subject string) (users.User, error)
}

// Dashboards reads the dashboards a user may see.
type Dashboards interface {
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
}

// Deps are what the Overview draws from.
type Deps struct {
	// Frame builds the page's shell.
	Frame *frame.Frame

	// Users reads owners' names.
	Users Users

	// Dashboards reads dashboards.
	Dashboards Dashboards

	// Widgets draws the widgets.
	Widgets widgets.Deps
}

// Page serves the Overview.
type Page struct {
	// deps are what the page draws from.
	deps Deps
}

// New returns the Overview.
//
// Parameters:
//   - deps: what it draws from.
//
// Returns:
//   - *Page: the page.
func New(deps Deps) *Page {
	return &Page{deps: deps}
}

// Register installs the page's routes.
//
// Parameters:
//   - router: where the routes go, behind the sign-in handlers.
func (s *Page) Register(router frame.Router) {
	router.Get("/", s.overview)
	router.Get("/dashboards/:id", s.overview)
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
//   - overviewUI.View: the dashboard.
//   - error: a failed query.
func (s *Page) board(
	c fiber.Ctx, view *frame.Page, list []dashboards.Dashboard, current *dashboards.Dashboard,
) (overviewUI.View, error) {
	board := overviewUI.View{
		Name: current.Name, SharedBy: "", Tabs: make([]overviewUI.Tab, 0, len(list)),
		Widgets: make([]overviewUI.Widget, 0, len(current.Layout.Widgets)), Hidden: 0,
	}

	for _, dashboard := range list {
		board.Tabs = append(board.Tabs, overviewUI.Tab{
			ID: dashboard.ID, Name: dashboard.Name, Active: dashboard.ID == current.ID, Shared: dashboard.Shared,
		})
	}

	if current.Owner != "" && current.Owner != view.Caller.User.Subject && !current.Editable {
		board.SharedBy = current.Owner

		owner, err := s.deps.Users.Get(c.Context(), current.Owner)
		if err == nil {
			board.SharedBy = owner.Name
		}
	}

	builder := widgets.NewBuilder(s.deps.Widgets, view, s.now())

	for i := range current.Layout.Widgets {
		widget, visible, err := builder.Build(c.Context(), &current.Layout.Widgets[i])
		if err != nil {
			return overviewUI.View{}, fmt.Errorf("draw widget %s: %w", current.Layout.Widgets[i].ID, err)
		}

		if visible {
			board.Widgets = append(board.Widgets, widget)
		} else {
			board.Hidden++
		}
	}

	return board, nil
}

// now returns the current time.
//
// Returns:
//   - [time.Time]: the time.
func (*Page) now() time.Time {
	return time.Now()
}

// overview draws the Overview with the dashboard a request names. Without one,
// it draws the caller's start dashboard, or else their first.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a dashboard the caller cannot see, or a failed query.
func (s *Page) overview(c fiber.Ctx) error {
	view, err := s.deps.Frame.Page(c, "Overview", "overview")
	if err != nil {
		return err
	}

	caller := boardCaller(c)

	list, err := s.deps.Dashboards.List(c.Context(), caller)
	if err != nil {
		return boardError(err)
	}

	wanted := c.Params("id", view.Preferences.StartDashboard)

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

	return frame.Render(c, view.Shell, overviewUI.Page(board))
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
