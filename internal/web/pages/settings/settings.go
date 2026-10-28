// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	settingsUI "github.com/nicholas-fedor/gpsu/internal/web/ui/settings"
)

// Deps are what the pages draw from.
type Deps struct {
	// Frame builds the pages' shell.
	Frame *frame.Frame

	// Access reads and changes what each role may do.
	Access Access

	// Defaults reads and changes the choices forms offer and start with.
	Defaults Defaults

	// Backups keeps the backups and restores them.
	Backups Backups

	// Live ends each user's live streams after a restore.
	Live *live.Hub

	// Notifications keeps the notification targets and where they may send,
	// or is nil for no notifications.
	Notifications Notifications

	// Themes keeps the themes and the site's defaults.
	Themes Themes

	// Servers keeps the servers gpsu controls.
	Servers Servers

	// Dashboards keeps how the site offers dashboards to everyone.
	Dashboards Dashboards

	// Provider keeps the identity provider, or is nil for no Sign-in page.
	Provider Provider

	// Limits keeps the limits on signing in, or is nil for no card that sets
	// them.
	Limits Limits

	// Plans keeps when the daily backup runs and how many backups stay.
	Plans Plans

	// Retention keeps how long the history stays.
	Retention Retention

	// Learning keeps the learning settings, or is nil for no Learning page.
	Learning Learning
}

// Page serves the Settings pages.
type Page struct {
	// deps are what the pages draw from.
	deps Deps
}

// tab is one of the Settings pages.
type tab struct {
	// key names it in its path.
	key string

	// label names it in the tabs.
	label string

	// about says what the page is for under the Settings title.
	about string
}

// doneSaved is the ?done= value after a page saves its settings.
const doneSaved = "saved"

// tabs are the Settings pages in order.
var tabs = []tab{
	{key: "access", label: "Access", about: "Choose what viewers and operators can do."},
	{key: "sign-in", label: "Sign-in", about: "Choose how users sign in."},
	{key: "defaults", label: "Defaults", about: "Choose the options forms offer and start with."},
	{key: "backups", label: "Backups", about: "Back up gpsu's data and choose how long its history stays."},
	{key: "notifications", label: "Notifications", about: "Send alerts to chat, email, and other services."},
	{key: "themes", label: "Themes", about: "Choose the color themes users can pick."},
	{key: "servers", label: "Servers", about: "Add and change the servers gpsu controls."},
	{key: "learning", label: "Learning", about: "Tune how curves learn from readings."},
	{key: "dashboards", label: "Dashboards", about: "Choose the built-in dashboards and the start page."},
}

// New returns the Settings pages.
//
// Parameters:
//   - deps: what they draw from.
//
// Returns:
//   - *Page: the pages.
func New(deps Deps) *Page {
	return &Page{deps: deps}
}

// Register installs the pages' routes. Only admins reach them.
//
// Parameters:
//   - router: where the routes go, behind the sign-in handlers.
func (s *Page) Register(router frame.Router) {
	admins := router.With(authz.RequireRole(auth.RoleAdmin))

	admins.Get("/settings", s.first)
	admins.Get("/settings/access", s.showAccess)
	admins.Post("/settings/access", s.saveAccess)
	admins.Post("/settings/access/reset", s.resetAccess)
	admins.Get("/settings/defaults", s.showDefaults)
	admins.Post("/settings/defaults", s.saveDefaults)
	admins.Post("/settings/defaults/reset", s.resetDefaults)
	admins.Get("/settings/backups", s.showBackups)
	admins.Post("/settings/backups", s.createBackup)
	admins.Post("/settings/backups/upload", s.uploadBackup)
	admins.Post("/settings/backups/plan", s.saveBackupPlan)
	admins.Post("/settings/backups/history", s.saveHistory)
	admins.Get("/settings/backups/:id/download", s.downloadBackup)
	admins.Post("/settings/backups/:id/restore", s.restoreBackup)
	admins.Get("/settings/themes", s.showThemes)
	admins.Post("/settings/themes/defaults", s.saveThemeDefaults)
	admins.Post("/settings/themes/import", s.readThemeFile)
	admins.Post("/settings/themes/import/confirm", s.importTheme)
	admins.Get("/settings/themes/:id", s.showEditor)
	admins.Post("/settings/themes/:id", s.saveTheme)
	admins.Post("/settings/themes/:id/preview", s.previewTheme)
	admins.Post("/settings/themes/:id/duplicate", s.duplicateTheme)
	admins.Post("/settings/themes/:id/delete", s.deleteTheme)
	admins.Get("/settings/themes/:id/export", s.exportTheme)
	admins.Get("/settings/servers", s.showServers)
	admins.Post("/settings/servers", s.createServer)
	admins.Get("/settings/servers/:name", s.showServer)
	admins.Post("/settings/servers/:name", s.saveServer)
	admins.Post("/settings/servers/:name/sensors", s.readSensors)
	admins.Post("/settings/servers/:name/test", s.testServer)
	admins.Post("/settings/servers/:name/remove", s.removeServer)
	admins.Get("/settings/dashboards", s.showDashboards)
	admins.Post("/settings/dashboards", s.saveDashboards)
	s.registerNotifications(admins)
	s.registerLearning(admins)
	s.registerSignIn(admins)
}

// first sends the browser to the first Settings page.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failure to redirect.
func (*Page) first(c fiber.Ctx) error {
	return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/" + tabs[0].key)
}

// registerLearning installs the Learning page's routes. Without a learner
// there is no page.
//
// Parameters:
//   - admins: where the routes go, behind the admin guard.
func (s *Page) registerLearning(admins frame.Router) {
	if s.deps.Learning == nil {
		return
	}

	admins.Get("/settings/learning", s.showLearning)
	admins.Post("/settings/learning", s.saveLearning)
}

// registerNotifications installs the Notifications page's routes. Without a
// notifications service there is no page.
//
// Parameters:
//   - admins: where the routes go, behind the admin guard.
func (s *Page) registerNotifications(admins frame.Router) {
	if s.deps.Notifications == nil {
		return
	}

	admins.Get("/settings/notifications", s.showNotifications)
	admins.Post("/settings/notifications", s.createTarget)
	admins.Post("/settings/notifications/policy", s.savePolicy)
	admins.Post("/settings/notifications/test", s.testTarget)
	admins.Post("/settings/notifications/:id", s.updateTarget)
	admins.Post("/settings/notifications/:id/delete", s.deleteTarget)
	admins.Post("/settings/notifications/:id/test", s.testTarget)
}

// registerSignIn installs the Sign-in page's routes. Without a provider
// service there is no page.
//
// Parameters:
//   - admins: where the routes go, behind the admin guard.
func (s *Page) registerSignIn(admins frame.Router) {
	if s.deps.Provider == nil {
		return
	}

	admins.Get("/settings/sign-in", s.showSignIn)
	admins.Post("/settings/sign-in", s.saveSignIn)
	admins.Post("/settings/sign-in/remove", s.removeSignIn)

	if s.deps.Limits != nil {
		admins.Post("/settings/sign-in/limits", s.saveSignInLimits)
	}
}

// tabsOf returns the tabs with one shown.
//
// Parameters:
//   - active: the shown tab's key.
//
// Returns:
//   - []settingsUI.Tab: the tabs.
func tabsOf(active string) []settingsUI.Tab {
	shown := make([]settingsUI.Tab, 0, len(tabs))

	for _, page := range tabs {
		shown = append(shown, settingsUI.Tab{
			Label: page.label, Href: "/settings/" + page.key, About: page.about, Active: page.key == active,
		})
	}

	return shown
}

// sentence turns a service's refusal into a sentence for the page. A
// service that doesn't refuse with [refusal.Newf] yet has its sentinel's
// text left out instead.
//
// Parameters:
//   - err: the refusal.
//   - sentinel: the service's error for a refusal.
//
// Returns:
//   - string: the reason.
func sentence(err, sentinel error) string {
	if reason := refusal.Sentence(err); reason != "" {
		return reason
	}

	reason := strings.TrimPrefix(err.Error(), sentinel.Error()+": ")

	return strings.ToUpper(reason[:1]) + reason[1:] + "."
}
