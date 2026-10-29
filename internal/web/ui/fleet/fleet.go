// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fleet

import "github.com/nicholas-fedor/gpsu/internal/web/ui"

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
