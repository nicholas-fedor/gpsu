// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/fleet"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/widgets"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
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

	// Delete removes a dashboard the caller may change.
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

	// Site returns how the site offers dashboards to everyone.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - dashboards.Site: the choices.
	//   - error: a failed query.
	Site(ctx context.Context) (dashboards.Site, error)

	// Update replaces a dashboard the caller may change.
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
	Update(
		ctx context.Context, caller dashboards.Caller, id string, draft dashboards.Draft,
	) (dashboards.Dashboard, error)
}

// Defaults are the override choices.
type Defaults interface {
	// Overrides returns the override choices that apply now.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - defaults.Overrides: the choices.
	//   - error: a failed query.
	Overrides(ctx context.Context) (defaults.Overrides, error)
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

	// Defaults say how long handing all to the iDRAC lasts.
	Defaults Defaults

	// Servers returns the names of the servers gpsu controls in order.
	Servers func() []string
}

// Page serves the Overview.
type Page struct {
	// deps are what the page draws from.
	deps Deps
}

// badgesUpTo is the most servers the Overview shows one badge each for. More
// servers get a summary.
const badgesUpTo = 6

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

// FanControl says who controls the servers' fans. Up to six servers each show
// their own badge. More show a summary. A stopped server counts too.
//
// Parameters:
//   - servers: every server.
//
// Returns:
//   - overviewUI.FanControl: who controls the fans.
func FanControl(servers []frame.Server) overviewUI.FanControl {
	if len(servers) > badgesUpTo {
		return overviewUI.FanControl{Summary: new(fleet.Summary(servers)), Servers: nil}
	}

	fans := overviewUI.FanControl{Summary: nil, Servers: make([]overviewUI.Server, 0, len(servers))}

	for i := range servers {
		server := &servers[i]

		fans.Servers = append(fans.Servers, overviewUI.Server{
			Control: server.Control.View(server.Name), Running: server.Running,
		})
	}

	return fans
}

// Register installs the page's routes.
//
// Parameters:
//   - router: where the routes go, behind the sign-in handlers.
func (s *Page) Register(router frame.Router) {
	router.Get("/", s.overview)
	router.Post("/dashboards/new", s.create)
	router.Get("/dashboards/:id", s.overview)
	router.Get("/dashboards/:id/edit", s.edit)
	router.Post("/dashboards/:id/edit", s.step)
}

// bar says who controls each server's fans. It offers handing them all to
// the iDRAC when the caller's role may.
//
// Parameters:
//   - ctx: cancellation.
//   - view: the page.
//
// Returns:
//   - overviewUI.Fleet: the bar above the dashboard.
//   - error: a failed query.
func (s *Page) bar(ctx context.Context, view *frame.Page) (overviewUI.Fleet, error) {
	bar := overviewUI.Fleet{FanControl: FanControl(view.Servers), HandAll: ""}

	if !view.Caller.Access.Can(access.HandToIDRAC) {
		return bar, nil
	}

	choices, err := s.deps.Defaults.Overrides(ctx)
	if err != nil {
		return overviewUI.Fleet{}, fmt.Errorf("read override choices: %w", err)
	}

	bar.HandAll = defaults.Label(choices.HandAll)

	return bar, nil
}

// board builds the drawn dashboard with its tabs and the widgets the caller
// may see. It names the owner when the dashboard is someone else's shared one.
//
// Parameters:
//   - c: the request.
//   - view: the page.
//   - list: the dashboards the caller may see.
//   - current: the dashboard to draw.
//   - bar: who controls the servers' fans.
//
// Returns:
//   - overviewUI.View: the dashboard.
//   - error: a failed query.
func (s *Page) board(
	c fiber.Ctx, view *frame.Page, list []dashboards.Dashboard, current *dashboards.Dashboard, bar overviewUI.Fleet,
) (overviewUI.View, error) {
	board := overviewUI.View{
		Name: current.Name, SharedBy: "", Tabs: make([]overviewUI.Tab, 0, len(list)),
		Widgets: make([]overviewUI.Widget, 0, len(current.Layout.Widgets)), EditHref: editLink(current),
		CSRFToken: view.Shell.CSRFToken, Hidden: 0, CanCreate: view.Caller.Access.Can(access.BuildDashboards),
		Fleet: bar, DuplicateHref: duplicateLink(view, current),
		ManageHref: manageLink(view, current),
	}

	for _, dashboard := range list {
		board.Tabs = append(board.Tabs, overviewUI.Tab{
			ID: dashboard.ID, Name: dashboard.Name, Active: dashboard.ID == current.ID,
			Shared: dashboard.Shared && !dashboards.BuiltIn(dashboard.ID),
		})
	}

	if current.Owner != "" && current.Owner != view.Caller.User.Subject && !current.Editable {
		board.SharedBy = current.Owner

		owner, err := s.deps.Users.Get(c.Context(), current.Owner)
		if err == nil {
			board.SharedBy = owner.Name
		}
	}

	builder := widgets.NewBuilder(s.deps.Widgets, view.Caller.Access, &view.Preferences, s.now())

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
// it draws the caller's start dashboard. Failing that, it draws the site's.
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

	current, err := s.deps.Dashboards.Get(c.Context(), caller, c.Params("id", view.Preferences.StartDashboard))
	if c.Params("id") == "" && err != nil {
		var site dashboards.Site

		site, err = s.deps.Dashboards.Site(c.Context())
		current = startOf(list, site.Start)
	}

	if err != nil {
		return boardError(err)
	}

	bar, err := s.bar(c.Context(), &view)
	if err != nil {
		return err
	}

	board, err := s.board(c, &view, list, &current, bar)
	if err != nil {
		return err
	}

	view.Follow("dashboard", current.ID)

	view.Shell.Readouts = append(view.Shell.Readouts, layout.Readout{Label: "Dashboard", Value: current.Name})

	return frame.Render(c, view.Shell, overviewUI.Page(board))
}

// startOf returns the dashboard to open when the caller chose none. That is
// the site's start page. A caller who may not see it gets the built-in one of
// the last 24 hours. Failing that, they get their first dashboard.
//
// Parameters:
//   - list: the dashboards the caller may see. It is never empty.
//   - start: the site's start page, or "" for the last 24 hours.
//
// Returns:
//   - dashboards.Dashboard: the dashboard.
func startOf(list []dashboards.Dashboard, start string) dashboards.Dashboard {
	for _, wanted := range []string{start, dashboards.DefaultID} {
		for _, dashboard := range list {
			if dashboard.ID == wanted {
				return dashboard
			}
		}
	}

	return list[0]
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

// boardError maps a failure to read or change a dashboard to its response.
// One the caller cannot see is not found. A change they may not make is
// forbidden.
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

	if errors.Is(err, dashboards.ErrForbidden) {
		return fiber.ErrForbidden
	}

	return fmt.Errorf("draw dashboard: %w", err)
}

// manageLink links admins from a built-in dashboard to where they choose the
// built-in dashboards everyone may open.
//
// Parameters:
//   - view: the page.
//   - current: the dashboard.
//
// Returns:
//   - string: the link, or "" for another dashboard or caller.
func manageLink(view *frame.Page, current *dashboards.Dashboard) string {
	if !dashboards.BuiltIn(current.ID) || view.Caller.User.Role != auth.RoleAdmin {
		return ""
	}

	return "/settings/dashboards"
}

// duplicateLink links to editing a copy of a dashboard when the caller may
// build one.
//
// Parameters:
//   - view: the page.
//   - current: the dashboard.
//
// Returns:
//   - string: the link, or "" for a caller who may not build dashboards.
func duplicateLink(view *frame.Page, current *dashboards.Dashboard) string {
	if !view.Caller.Access.Can(access.BuildDashboards) {
		return ""
	}

	return editHref(newDraftID) + "?from=" + url.QueryEscape(current.ID)
}

// editLink links to editing a dashboard the caller may change.
//
// Parameters:
//   - current: the dashboard.
//
// Returns:
//   - string: the link, or "" for one the caller may not change.
func editLink(current *dashboards.Dashboard) string {
	if !current.Editable || dashboards.BuiltIn(current.ID) {
		return ""
	}

	return editHref(current.ID)
}
