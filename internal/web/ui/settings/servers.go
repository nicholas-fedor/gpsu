// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import "github.com/nicholas-fedor/gpsu/internal/web/ui"

// Servers is the Servers settings page.
type Servers struct {
	// Check is a test just run, or nil.
	Check *ServerCheck

	// Removing asks to confirm removing a server, or is nil.
	Removing *ServerRow

	// Notice confirms a change, or is "".
	Notice string

	// Error explains a change that failed, or is "".
	Error string

	// CSRFToken is the session's token. Every form sends it.
	CSRFToken string

	// Tabs are the Settings pages' tabs.
	Tabs []Tab

	// Controls are the search and the tabs that narrow the list by state.
	Controls ui.ListControls

	// Rows are the servers the search and the tab show, in name order.
	Rows []ServerRow

	// HasServers reports that gpsu has servers, whether or not the search
	// and the tab show any.
	HasServers bool
}

// ServerRow is one server in the list.
type ServerRow struct {
	// Name names it.
	Name string

	// Host is its BMC's address.
	Host string

	// Template names the policy it starts from.
	Template string

	// Password says where its password is kept: "Seal key" or "Vault".
	Password string

	// Changed is when its settings last changed.
	Changed string

	// State says whether it controls its fans, observes them, or stopped.
	State string

	// Problem says why it did not start, or is "".
	Problem string

	// Tone is how its state reads.
	Tone ui.Tone

	// Running reports a server whose controller runs. Only such a server
	// can be tested.
	Running bool
}

// ServerCheck is what a test read from a server's BMC.
type ServerCheck struct {
	// Name names the server.
	Name string

	// Summary names the firmware, the IPMI version, and the power.
	Summary string

	// Sensors are the BMC's sensors in repository order.
	Sensors []SensorRow
}

// SensorRow is one sensor a test read.
type SensorRow struct {
	// Number is the sensor number such as "0x04".
	Number string

	// Name is the sensor ID string.
	Name string

	// Role is the role gpsu gives it, or "" for a sensor it does not read.
	Role string

	// Reading is its value with its unit, or "unavailable".
	Reading string
}

// CLISnippet shows the server commands beside the list.
const CLISnippet = `gpsu server add r730xd \
  --host idrac.example \
  --username gpsu \
  --template balanced

gpsu server show r730xd
gpsu server edit r730xd --min-percent 15`
