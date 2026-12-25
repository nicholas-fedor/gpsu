// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fleet

import (
	"slices"

	"github.com/a-h/templ"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// View is the Servers page.
type View struct {
	// Controls are the search and the tabs that narrow the list by who runs
	// the fans.
	Controls ui.ListControls

	// Rows are the servers the search and the tab show, in name order.
	Rows []Row

	// HasServers reports that gpsu has servers, whether or not the search
	// and the tab show any.
	HasServers bool
}

// Row is one server in the list.
type Row struct {
	// Readings are its latest readings.
	Readings Readings

	// Control says who runs its fans. Its server names the row. A stopped
	// server's says why it stopped.
	Control ui.ControlView

	// Running reports a server whose fan control runs. Only such a server has
	// a page to open.
	Running bool
}

// Readings are a server's latest readings as the list shows them. A reading
// gpsu doesn't have is "–".
type Readings struct {
	// CPU is the hottest CPU such as "44 °C".
	CPU string

	// Inlet is the inlet temperature such as "22 °C".
	Inlet string

	// Fans is the fan speed with the average RPM such as "10% · 3240 rpm".
	Fans string

	// Power is the power draw such as "174 W".
	Power string
}

// Summary counts the servers by who runs their fans. It names the servers
// that need attention. The Overview shows it in place of one badge per
// server once there are many.
type Summary struct {
	// Kinds are the kinds of fan control in use with how many servers each
	// has. Each links to its tab on the Servers page.
	Kinds []ui.Filter

	// Attention are the first servers that need attention.
	Attention []ui.ControlView

	// Total is how many servers there are.
	Total int

	// Attending is how many servers need attention.
	Attending int

	// More is how many servers that need attention Attention leaves out.
	More int
}

// The tab of the servers that need attention.
const (
	// AttentionTab is the tab's key.
	AttentionTab = "attention"

	// AttentionHref links to the tab.
	AttentionHref templ.SafeURL = "/servers?filter=" + AttentionTab
)

// sameServers reports whether two views show the same servers. A running
// server's fan control and readings may differ. The live stream replaces those on
// their own.
//
// Parameters:
//   - other: the other view.
//
// Returns:
//   - bool: false when a server joined, left, started, or stopped.
func (v *View) sameServers(other *View) bool {
	return v.HasServers == other.HasServers && slices.EqualFunc(v.Rows, other.Rows, func(a, b Row) bool {
		if a.Running && b.Running {
			return a.Control.Server == b.Control.Server
		}

		return a.Running == b.Running && a.Control == b.Control
	})
}
