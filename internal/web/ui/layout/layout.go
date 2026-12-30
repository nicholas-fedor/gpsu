// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package layout

import (
	"time"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// Shell is what every signed-in page shares. It holds the sidebar and the
// signed-in user. The request's context carries the page's themes.
type Shell struct {
	// Title is the page's title.
	Title string

	// Version is gpsu's version. It shows beside gpsu's name.
	Version string

	// Active names the sidebar entry of the page. Examples are "overview" and
	// a server's name.
	Active string

	// UserName is the signed-in user's name.
	UserName string

	// CSRFToken is the session's token. Every change sends it.
	CSRFToken string

	// Role is the signed-in user's role.
	Role auth.Role

	// Stream is the live stream the page follows, or "" when paused or not
	// live.
	Stream string

	// Pause links to the page without the live stream.
	Pause string

	// Resume links to the page with the live stream when the page is paused.
	Resume string

	// AsOf says when the page's readings are from.
	AsOf string

	// Readouts are label and value pairs the page adds to the live bar. They
	// come before the time. The Overview names its dashboard here.
	Readouts []Readout

	// Attention is how urgently the fleet needs an admin to look at it. The
	// tab's icon shows it.
	Attention ui.Tone

	// Servers are the servers in the sidebar.
	Servers []NavServer
}

// Readout is one label and value of the live bar.
type Readout struct {
	// Label names the value.
	Label string

	// Value is the value.
	Value string
}

// NavServer is one server in the sidebar.
type NavServer struct {
	// Name is the server's name.
	Name string

	// Status is a few characters on who controls its fans. Examples are
	// "11%" and "iDRAC".
	Status string

	// Attention is how urgently the server needs an admin to look at it. A
	// server that needs attention has a mark.
	Attention ui.Tone
}

// FeedTimeout is how long an open page waits for its live stream to connect or
// send a message before it tries again. The stream must send one more often.
const FeedTimeout = 45 * time.Second

// The labels of the two sidebars. A page draws both and shows the one that fits
// the screen.
const (
	// mainSidebar labels the sidebar beside the page.
	mainSidebar = "Main"

	// menuSidebar labels the sidebar in a phone's menu.
	menuSidebar = "Menu"
)

// icons are the tab's icons by how urgently the fleet needs attention.
var icons = map[ui.Tone]string{
	ui.ToneNormal:   "favicon.svg",
	ui.ToneInfo:     "favicon.svg",
	ui.ToneWarn:     "favicon-warn.svg",
	ui.ToneCritical: "favicon-critical.svg",
}

// toneDots are the status marks of the tones. They are spelled out in full
// so Tailwind finds them. Only the tones that need attention have a mark.
var toneDots = map[ui.Tone]string{
	ui.ToneNormal:   "",
	ui.ToneInfo:     "",
	ui.ToneWarn:     "bg-warn",
	ui.ToneCritical: "bg-critical",
}

// IsAdmin reports a signed-in admin. An admin sees the admin pages.
//
// Returns:
//   - bool: true for an admin.
func (s *Shell) IsAdmin() bool {
	return s.Role == auth.RoleAdmin
}

// iconOf returns the file name of the tab's icon for how urgently the fleet
// needs attention. A warning or a critical state adds a mark in its color.
//
// Parameters:
//   - attention: how urgently the fleet needs attention.
//
// Returns:
//   - string: the icon's file name under the static files.
func iconOf(attention ui.Tone) string {
	if icon, ok := icons[attention]; ok {
		return icon
	}

	return icons[ui.ToneNormal]
}

// dotClass returns the class of a tone's status mark.
//
// Parameters:
//   - tone: the tone.
//
// Returns:
//   - string: the class, or "" for a tone without a mark.
func dotClass(tone ui.Tone) string {
	return toneDots[tone]
}
