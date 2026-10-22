// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package layout

import (
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// Shell is what every signed-in page shares. It holds the sidebar and the
// signed-in user. It also holds the page's theme.
type Shell struct {
	// Title is the page's title.
	Title string

	// Version is gpsu's version, shown beside its name.
	Version string

	// Theme is "light" or "dark", or "" to follow the device.
	Theme string

	// Active names the sidebar entry of the page, such as "overview" or a
	// server's name.
	Active string

	// UserName is the signed-in user's name.
	UserName string

	// CSRFToken is the session's token, sent with every change.
	CSRFToken string

	// Role is the signed-in user's role.
	Role auth.Role

	// Stream is the live stream the page follows, or "" when paused or not
	// live.
	Stream string

	// Pause links to the page without the live stream.
	Pause string

	// Resume links to the page with the live stream, when paused.
	Resume string

	// AsOf says when the page's readings are from.
	AsOf string

	// Servers are the servers in the sidebar.
	Servers []NavServer
}

// NavServer is one server in the sidebar.
type NavServer struct {
	// Name is the server's name.
	Name string

	// Status is a few characters on who controls its fans, such as "11%"
	// or "iDRAC".
	Status string

	// Tone is how the status reads at a glance.
	Tone ui.Tone
}

// CSRFField names the form field that carries the CSRF token.
const CSRFField = "_csrf"

// toneDots are the classes of each tone's status dot.
var toneDots = map[ui.Tone]string{
	ui.ToneNormal:   "bg-text-subtle",
	ui.ToneInfo:     "bg-info",
	ui.ToneWarn:     "bg-warn",
	ui.ToneCritical: "bg-critical",
}

// IsAdmin reports a signed-in admin, who sees the admin pages.
//
// Returns:
//   - bool: true for an admin.
func (s *Shell) IsAdmin() bool {
	return s.Role == auth.RoleAdmin
}

// dotClass returns the class of a tone's status dot.
//
// Parameters:
//   - tone: the tone.
//
// Returns:
//   - string: the class.
func dotClass(tone ui.Tone) string {
	if class, ok := toneDots[tone]; ok {
		return class
	}

	return toneDots[ui.ToneNormal]
}
