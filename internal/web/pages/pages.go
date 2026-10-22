// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package pages

import (
	"context"
	"slices"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/charts"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/overrides"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
)

// Users reads the signed-in user's preferences and other users' names.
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

	// Preferences returns a user's preferences.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//
	// Returns:
	//   - users.Preferences: the preferences.
	//   - error: a failed query.
	Preferences(ctx context.Context, subject string) (users.Preferences, error)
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

// Charts reads the series a widget draws.
type Charts interface {
	// Catalog returns a server's series that a role may chart.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - server: the server's name.
	//   - policy: the caller's role's policy.
	//
	// Returns:
	//   - []charts.SeriesInfo: the series.
	//   - error: a failed query.
	Catalog(ctx context.Context, server string, policy access.Policy) ([]charts.SeriesInfo, error)

	// Read returns the readings of some series.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - policy: the caller's role's policy.
	//   - query: the series, range, and points.
	//
	// Returns:
	//   - charts.Result: the readings.
	//   - error: a failed query.
	Read(ctx context.Context, policy access.Policy, query charts.Query) (charts.Result, error)
}

// Events reads the audit log, for a server's events.
type Events interface {
	// Events returns the audit log's newest events.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - limit: the most events.
	//
	// Returns:
	//   - []store.Event: the events, newest first.
	//   - error: a failed query.
	Events(ctx context.Context, limit int) ([]store.Event, error)
}

// Overrides reads, sets, and ends the servers' overrides.
type Overrides interface {
	// Clear ends a server's override early.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who ends it.
	//   - server: the server's name.
	//
	// Returns:
	//   - error: [overrides.ErrForbidden], or a failure to store the change.
	Clear(ctx context.Context, actor overrides.Actor, server string) error

	// Get returns a server's active override.
	//
	// Parameters:
	//   - server: the server's name.
	//
	// Returns:
	//   - *control.Override: the override, or nil for none.
	Get(server string) *control.Override

	// Set replaces a server's override.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who sets it.
	//   - server: the server's name.
	//   - request: the override.
	//
	// Returns:
	//   - control.Override: the override set.
	//   - error: [overrides.ErrInvalid], [overrides.ErrForbidden], or a
	//     failure to store it.
	Set(ctx context.Context, actor overrides.Actor, server string, request overrides.Request) (control.Override, error)
}

// Deps are what the pages draw from.
type Deps struct {
	// Users reads preferences and names.
	Users Users

	// Dashboards reads dashboards.
	Dashboards Dashboards

	// Charts reads series.
	Charts Charts

	// History reads the audit log.
	History Events

	// Overrides reads overrides.
	Overrides Overrides

	// Live is the servers' live state.
	Live *live.Hub

	// Configs are each server's configuration, by name.
	Configs map[string]control.Config
}

// Pages draws gpsu's web pages for signed-in browsers.
type Pages struct {
	// deps are what the pages draw from.
	deps Deps
}

// New returns the pages.
//
// Parameters:
//   - deps: what they draw from.
//
// Returns:
//   - *Pages: the pages.
func New(deps Deps) *Pages {
	return &Pages{deps: deps}
}

// Register installs the pages' routes, each behind the handlers that sign
// the browser in.
//
// Parameters:
//   - router: where the routes go.
//   - guards: the session, CSRF, and sign-in handlers, in order.
func (s *Pages) Register(router fiber.Router, guards ...any) {
	overview := append(slices.Clone(guards), fiber.Handler(s.overview))

	router.Get("/", overview[0], overview[1:]...)
	router.Get("/dashboards/:id", overview[0], overview[1:]...)

	for path, handler := range map[string]fiber.Handler{
		"/servers/:name": s.server, "/servers/:name/override": s.reviewOverride, "/live": s.liveStream(),
	} {
		chain := append(slices.Clone(guards), handler)
		router.Get(path, chain[0], chain[1:]...)
	}

	for path, handler := range map[string]fiber.Handler{
		"/servers/:name/override": s.setOverride, "/servers/:name/override/end": s.endOverride,
	} {
		chain := append(slices.Clone(guards), handler)
		router.Post(path, chain[0], chain[1:]...)
	}
}

// now returns the current time.
//
// Returns:
//   - [time.Time]: the time.
func (*Pages) now() time.Time {
	return time.Now()
}
