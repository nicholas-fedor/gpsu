// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"context"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
)

// History reads and appends the stored history. [store.Store] implements it.
type History interface {
	// Samples returns a server's ticks in a span.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - span: the server, times, and limit.
	//
	// Returns:
	//   - []store.Point: the ticks, oldest first.
	//   - error: a failed query.
	Samples(ctx context.Context, span store.Span) ([]store.Point, error)

	// Rollups returns a server's five-minute summaries in a span.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - span: the server, times, and limit.
	//
	// Returns:
	//   - []store.Point: the summaries, oldest first.
	//   - error: a failed query.
	Rollups(ctx context.Context, span store.Span) ([]store.Point, error)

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

	// Audit appends an event to the audit log.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - event: the event.
	//
	// Returns:
	//   - error: a failed insert.
	Audit(ctx context.Context, event store.Event) error
}

// Deps are what the API serves from.
type Deps struct {
	// Access shows and changes what each role may do.
	Access Access

	// Charts serves chartable series and their readings.
	Charts Charts

	// Dashboards keeps the dashboards users build.
	Dashboards Dashboards

	// History is the stored history.
	History History

	// Overrides sets and clears overrides.
	Overrides Overrides

	// Users decides access and manages users.
	Users users.Manager

	// Log records failures to write the audit log.
	Log control.Logger

	// Live is the servers' live state.
	Live *live.Hub
}

// API serves the JSON API, behind the web server's authentication.
type API struct {
	// deps are what the routes serve from.
	deps Deps
}

// keyError is the log key of an error.
const keyError = "error"

// New returns the API.
//
// Parameters:
//   - deps: what it serves from.
//
// Returns:
//   - *API: the API.
func New(deps Deps) *API {
	return &API{deps: deps}
}

// Register installs the API's routes, each behind the role or capability it
// needs.
//
// Parameters:
//   - v1: the group the routes go under, which authenticates every request.
func (s *API) Register(v1 fiber.Router) {
	v1.Get("/me", s.me)
	v1.Get("/servers", s.servers)
	v1.Get("/servers/:name", s.server)
	v1.Get("/servers/:name/history", authz.RequireCapability(access.ChartReadings), s.history)
	v1.Get("/servers/:name/series", s.seriesCatalog)
	v1.Get("/readings", s.readings)
	v1.Get("/dashboards", s.listDashboards)
	v1.Post("/dashboards", s.createDashboard)
	v1.Get("/dashboards/:id", s.getDashboard)
	v1.Put("/dashboards/:id", s.updateDashboard)
	v1.Delete("/dashboards/:id", s.deleteDashboard)
	v1.Get("/events", s.events())
	v1.Get("/audit", authz.RequireRole(auth.RoleAdmin), s.auditLog)
	v1.Put("/servers/:name/override", s.setOverride)
	v1.Delete("/servers/:name/override", authz.RequireRole(auth.RoleOperator), s.clearOverride)

	admin, interactive := authz.RequireRole(auth.RoleAdmin), authz.RequireInteractive
	v1.Get("/users", admin, s.listUsers)
	v1.Get("/users/:subject", s.selfOrAdmin, s.getUser)
	v1.Patch("/users/:subject", admin, interactive, s.changeUser)
	v1.Get("/users/:subject/logins", s.selfOrAdmin, s.listLogins)
	v1.Delete("/users/:subject/logins/:id", s.selfOrAdmin, interactive, s.revokeLogin)
	v1.Post("/users/:subject/sign-out", s.selfOrAdmin, interactive, s.signOutEverywhere)
	v1.Get("/users/:subject/preferences", s.self, s.getPreferences)
	v1.Put("/users/:subject/preferences", s.self, s.putPreferences)
	v1.Get("/users/:subject/tokens", s.selfOrAdmin, s.listTokens)
	v1.Post("/users/:subject/tokens", s.self, interactive, s.createToken)
	v1.Delete("/users/:subject/tokens/:id", s.selfOrAdmin, interactive, s.deleteToken)
	v1.Get("/access", admin, s.getAccess)
	v1.Put("/access", admin, interactive, s.putAccess)
	v1.Delete("/access", admin, interactive, s.resetAccess)
}

// record appends an event about a server to the audit log, logging a
// failure to append it.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who acted.
//   - action: what happened.
//   - server: the server, or "".
//   - detail: context for it.
func (s *API) record(ctx context.Context, actor, action, server, detail string) {
	err := s.deps.History.Audit(ctx, store.Event{
		Time: s.now(), Actor: actor, Action: action, Server: server, Detail: detail,
	})
	if err != nil {
		s.deps.Log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}
}
