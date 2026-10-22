// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	settingsUI "github.com/nicholas-fedor/gpsu/internal/web/ui/settings"
)

// Deps are what the pages draw from.
type Deps struct {
	// Frame builds the pages' shell.
	Frame *frame.Frame

	// Access reads and changes what each role may do.
	Access Access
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
}

// tabs are the Settings pages, in order.
var tabs = []tab{{key: "access", label: "Access"}}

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

// Register installs the pages' routes, which only admins reach.
//
// Parameters:
//   - router: where the routes go, behind the sign-in handlers.
func (s *Page) Register(router frame.Router) {
	admins := router.With(authz.RequireRole(auth.RoleAdmin))

	admins.Get("/settings", s.first)
	admins.Get("/settings/access", s.showAccess)
	admins.Post("/settings/access", s.saveAccess)
	admins.Post("/settings/access/reset", s.resetAccess)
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
			Label: page.label, Href: "/settings/" + page.key, Active: page.key == active,
		})
	}

	return shown
}
