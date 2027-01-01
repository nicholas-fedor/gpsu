// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package pages

import (
	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/account"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/audit"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/fleet"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/overview"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/server"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/settings"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/status"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/stream"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/widgets"
)

// Users reads and changes the signed-in user's account and reads other
// users' names.
type Users interface {
	frame.Users
	overview.Users
	account.Users
	users.Users
	audit.Users
}

// Access reads and changes what each role may do.
type Access interface {
	users.Access
	settings.Access
}

// History reads the audit log.
type History interface {
	widgets.Events
	audit.Events
}

// Status reports how gpsu is doing.
type Status interface {
	status.Reporter
}

// Overrides reads and changes overrides.
type Overrides interface {
	server.Overrides
}

// Curves reads and changes which curve each server runs.
type Curves interface {
	server.Curves
}

// Defaults are the choices forms offer and start with.
type Defaults interface {
	overview.Defaults
	server.Defaults
	account.Defaults
	users.Defaults
	settings.Defaults
}

// Backups keeps the backups and restores them.
type Backups interface {
	settings.Backups
}

// BackupPlans keeps when the daily backup runs and how many backups stay.
type BackupPlans interface {
	settings.Plans
}

// Retention keeps how long the history stays.
type Retention interface {
	settings.Retention
}

// Learning keeps the learning settings.
type Learning interface {
	settings.Learning
}

// Notifications keeps the notification targets and their history.
type Notifications interface {
	settings.Notifications
}

// Accounts adds local accounts and changes their passwords.
type Accounts interface {
	users.Accounts
	account.Accounts
}

// Factors reads local accounts' second factors for My account and the user
// pages. It also makes the keys of new apps.
type Factors interface {
	account.Factors
	users.Factors
}

// Dashboards keeps the dashboards and how the site offers them.
type Dashboards interface {
	overview.Dashboards
	settings.Dashboards
}

// Inventory keeps the servers gpsu controls.
type Inventory interface {
	settings.Servers
}

// Themes picks and lists the themes.
type Themes interface {
	frame.Themes
	account.Themes
	settings.Themes
}

// Configs looks up each server's controller configuration.
type Configs interface {
	// Config returns a server's configuration.
	//
	// Parameters:
	//   - name: the server's name.
	//
	// Returns:
	//   - control.Config: the configuration.
	//   - bool: false for an unknown server.
	Config(name string) (control.Config, bool)

	// Names returns every server's name in order.
	//
	// Returns:
	//   - []string: the names.
	Names() []string
}

// Deps are what the pages draw from.
type Deps struct {
	// Users reads preferences and names.
	Users Users

	// Access reads and changes what each role may do.
	Access Access

	// Dashboards keeps the dashboards and how the site offers them.
	Dashboards Dashboards

	// Charts reads series.
	Charts widgets.Charts

	// History reads the audit log.
	History History

	// Overrides reads and changes overrides.
	Overrides Overrides

	// Defaults are the choices forms offer and start with.
	Defaults Defaults

	// Curves reads and changes which curve each server runs.
	Curves Curves

	// Status reports how gpsu is doing.
	Status Status

	// Backups keeps the backups and restores them.
	Backups Backups

	// Notifications keeps the notification targets and where they may send,
	// or is nil for no notifications.
	Notifications Notifications

	// Accounts adds local accounts, or is nil without them.
	Accounts Accounts

	// Factors reads local accounts' second factors, or is nil without
	// local accounts.
	Factors Factors

	// Themes picks and lists the themes.
	Themes Themes

	// Inventory keeps the servers gpsu controls.
	Inventory Inventory

	// Provider keeps the identity provider, or is nil.
	Provider settings.Provider

	// Limits keeps the limits on signing in, or is nil.
	Limits settings.Limits

	// Configs holds each server's configuration by name.
	Configs Configs

	// BackupPlans keeps when the daily backup runs and how many backups
	// stay.
	BackupPlans BackupPlans

	// Retention keeps how long the history stays.
	Retention Retention

	// Learning keeps the learning settings, or is nil for no Learning page.
	Learning Learning

	// Live is the servers' live state.
	Live *live.Hub

	// PublicURL is the URL users reach gpsu at.
	PublicURL string
}

// Pages serves gpsu's web pages to signed-in browsers.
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
func New(deps *Deps) *Pages {
	return &Pages{deps: *deps}
}

// Register installs every page's routes behind the handlers that sign the
// browser in.
//
// Parameters:
//   - router: where the routes go.
//   - guards: the session, CSRF, and sign-in handlers, in order.
func (s *Pages) Register(router fiber.Router, guards ...any) {
	shared := frame.New(frame.Deps{
		Users: s.deps.Users, Overrides: s.deps.Overrides, Themes: s.deps.Themes, Live: s.deps.Live,
		Configs: s.deps.Configs, Inventory: s.deps.Inventory,
	})
	drawn := widgets.Deps{Frame: shared, Charts: s.deps.Charts, Configs: s.deps.Configs, Events: s.deps.History}
	routes := frame.NewRouter(router, guards...)

	servers := fleet.New(fleet.Deps{Frame: shared, Live: s.deps.Live})
	servers.Register(routes)
	overview.New(overview.Deps{
		Frame: shared, Users: s.deps.Users, Dashboards: s.deps.Dashboards, Widgets: drawn, Defaults: s.deps.Defaults,
		Servers: s.deps.Configs.Names,
	}).Register(routes)
	server.New(server.Deps{
		Frame: shared, Overrides: s.deps.Overrides, Defaults: s.deps.Defaults, Curves: s.deps.Curves,
		Live: s.deps.Live, Configs: s.deps.Configs, Widgets: drawn,
	}).Register(routes)
	stream.New(stream.Deps{
		Dashboards: s.deps.Dashboards, Frame: shared, Live: s.deps.Live, Configs: s.deps.Configs, Widgets: drawn,
		Fleet: servers,
	}).Register(routes)
	account.New(account.Deps{
		Frame: shared, Users: s.deps.Users, Dashboards: s.deps.Dashboards, Themes: s.deps.Themes,
		Defaults: s.deps.Defaults, Live: s.deps.Live, Accounts: s.deps.Accounts, Factors: s.deps.Factors,
	}).Register(routes)
	users.New(users.Deps{
		Frame: shared, Users: s.deps.Users, Access: s.deps.Access, Defaults: s.deps.Defaults, Live: s.deps.Live,
		Accounts: s.deps.Accounts, Factors: s.deps.Factors, PublicURL: s.deps.PublicURL,
	}).Register(routes)
	status.New(status.Deps{Frame: shared, Status: s.deps.Status}).Register(routes)
	settings.New(settings.Deps{
		Frame: shared, Access: s.deps.Access, Defaults: s.deps.Defaults, Backups: s.deps.Backups, Live: s.deps.Live,
		Plans: s.deps.BackupPlans, Retention: s.deps.Retention, Learning: s.deps.Learning,
		Notifications: s.deps.Notifications,
		Themes:        s.deps.Themes,
		Servers:       s.deps.Inventory, Dashboards: s.deps.Dashboards, Provider: s.deps.Provider,
		Limits: s.deps.Limits,
	}).Register(routes)
	audit.New(audit.Deps{
		Frame: shared, Events: s.deps.History, Users: s.deps.Users, Servers: s.deps.Configs.Names,
	}).Register(routes)
}
