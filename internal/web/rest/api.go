// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"context"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/pprof"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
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

	// Defaults are the override choices.
	Defaults Defaults

	// Curves reads and changes which curve each server runs.
	Curves Curves

	// Users decides access and manages users.
	Users users.Manager

	// Log records failures.
	Log control.Logger

	// Live is the servers' live state.
	Live *live.Hub

	// Notifications keeps the notification targets and where they may send,
	// or is nil for no routes that manage them.
	Notifications Notifications

	// Inventory keeps the servers gpsu controls, or is nil for no routes
	// that manage them.
	Inventory Inventory

	// Provider keeps the identity provider, or is nil for no routes that
	// manage it.
	Provider Provider

	// BackupPlans keeps when the daily backup runs and how many backups stay,
	// or is nil for no routes that set them.
	BackupPlans BackupPlans

	// Retention keeps how long the history stays, or is nil for no routes
	// that set it.
	Retention Retention

	// Learning keeps the learning settings, or is nil for no routes that set
	// them.
	Learning Learning

	// Limits keeps the limits on signing in, or is nil for no routes that
	// manage them.
	Limits Limits

	// Profiling serves pprof to admins under /api/v1/debug/pprof.
	Profiling bool
}

// API serves the JSON API behind the web server's authentication.
type API struct {
	// deps are what the routes serve from.
	deps Deps
}

// Prefix is the path every API route sits under.
const Prefix = "/api/v1"

// New returns the API.
//
// Parameters:
//   - deps: what it serves from.
//
// Returns:
//   - *API: the API.
func New(deps *Deps) *API {
	return &API{deps: *deps}
}

// Register installs the API's routes. Each sits behind the role or capability
// it needs.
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
	v1.Get("/settings/dashboards", authz.RequireRole(auth.RoleAdmin), s.getDashboardSite)
	v1.Put("/settings/dashboards", authz.RequireRole(auth.RoleAdmin), s.putDashboardSite)
	v1.Get("/events", s.events())
	v1.Get("/audit", authz.RequireRole(auth.RoleAdmin), s.auditLog)
	v1.Get("/overrides", s.overrideChoices)
	v1.Post("/servers/hand-all", s.handAll)
	v1.Get("/servers/:name/curve", s.curveOf)
	v1.Put("/servers/:name/curve", s.saveCurve)
	v1.Post("/servers/:name/curve/rollback", s.rollbackCurve)
	v1.Put("/servers/:name/curve/pin", s.pinCurve)
	v1.Delete("/servers/:name/curve/pin", s.unpinCurve)
	v1.Put("/servers/:name/curve/learning", s.learnCurve)
	v1.Delete("/servers/:name/curve/learning", s.unlearnCurve)
	v1.Put("/servers/:name/override", s.setOverride)
	v1.Delete("/servers/:name/override", authz.RequireRole(auth.RoleOperator), s.clearOverride)

	s.registerUsers(v1)
	s.registerNotifications(v1)
	s.registerInventory(v1)
	s.registerProvider(v1)
	s.registerLimits(v1)
	s.registerBackupPlan(v1)
	s.registerRetention(v1)
	s.registerLearning(v1)

	if s.deps.Profiling {
		v1.Use("/debug/pprof", authz.RequireRole(auth.RoleAdmin), pprof.New(pprof.Config{Next: nil, Prefix: Prefix}))
	}
}

// registerUsers installs the routes of users and their logins and tokens. It
// also installs the access settings.
//
// Parameters:
//   - v1: the group the routes go under.
func (s *API) registerUsers(v1 fiber.Router) {
	admin, interactive := authz.RequireRole(auth.RoleAdmin), authz.RequireInteractive
	v1.Get("/users", admin, s.listUsers)
	v1.Get("/users/:subject", s.selfOrAdmin, s.getUser)
	v1.Patch("/users/:subject", admin, interactive, s.changeUser)
	v1.Get("/users/:subject/logins", s.selfOrAdmin, s.listLogins)
	v1.Delete("/users/:subject/logins/:id", s.selfOrAdmin, interactive, s.revokeLogin)
	v1.Post("/users/:subject/sign-out", s.selfOrAdmin, interactive, s.signOutEverywhere)
	v1.Post("/users/:subject/owner", admin, interactive, s.transferOwner)
	v1.Get("/users/:subject/preferences", s.self, s.getPreferences)
	v1.Put("/users/:subject/preferences", s.self, s.putPreferences)
	v1.Get("/users/:subject/tokens", s.selfOrAdmin, s.listTokens)
	v1.Post("/users/:subject/tokens", s.self, interactive, s.createToken)
	v1.Delete("/users/:subject/tokens/:id", s.selfOrAdmin, interactive, s.deleteToken)
	v1.Get("/access", admin, s.getAccess)
	v1.Put("/access", admin, interactive, s.putAccess)
	v1.Delete("/access", admin, interactive, s.resetAccess)
}

// messageOf returns what an error response says. A refusal says its reason.
// Any other error says its text.
//
// Parameters:
//   - err: the error.
//
// Returns:
//   - string: the message such as "template: missing".
func messageOf(err error) string {
	if reason, ok := refusal.Reason(err); ok {
		return reason
	}

	return err.Error()
}
