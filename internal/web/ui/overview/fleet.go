// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

import (
	"github.com/a-h/templ"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	fleetUI "github.com/nicholas-fedor/gpsu/internal/web/ui/fleet"
)

// Fleet is the bar above the dashboard. It says who controls each server's fans
// and holds the control that hands them all to the iDRAC.
type Fleet struct {
	// HandAll says how long handing all to the iDRAC lasts. An example is
	// "1 hour". It is "" when the user may not hand off.
	HandAll string

	// FanControl is who controls each server's fans.
	FanControl FanControl
}

// FanControl is who controls each server's fans. A small fleet shows each
// server. A larger one shows a summary.
type FanControl struct {
	// Summary counts the servers by who runs their fans, or is nil to show
	// each server.
	Summary *fleetUI.Summary

	// Servers are the servers when there is no summary.
	Servers []Server
}

// Server is one server of a small fleet.
type Server struct {
	// Control says who controls the server's fans.
	Control ui.ControlView

	// Running reports a server whose fan control runs. Only such a server has
	// a page to open.
	Running bool
}

// href returns where the server's badge leads.
//
// Returns:
//   - templ.SafeURL: the server's page, or the servers that need attention for
//     a stopped one.
func (s *Server) href() templ.SafeURL {
	if !s.Running {
		return fleetUI.AttentionHref
	}

	return templ.SafeURL("/servers/" + s.Control.Server)
}
