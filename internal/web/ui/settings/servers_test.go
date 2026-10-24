// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestServersPage covers the list. A running server can be tested. A
// stopped one says why. The page links to adding a server. A test's sensors
// show their role. Without servers, the list says how to start.
func TestServersPage(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, ServersPage(Servers{
		Check: &ServerCheck{
			Name: "r730xd", Summary: "Firmware 2.86",
			Sensors: []SensorRow{{Number: "0x04", Name: "Inlet Temp", Role: "Inlet", Reading: "21 °C"}},
		},
		CSRFToken: "token", KeyLine: "Sealed with key 7f3a9c21", Counts: "2 servers · 1 running",
		Tabs: []Tab{{Label: "Servers", Href: "/settings/servers", Active: true}},
		Rows: []ServerRow{
			{Name: "r640-nas", Host: "192.0.2.13", Template: "balanced", State: "Stopped", Problem: "no password", Tone: ui.ToneWarn},
			{Name: "r730xd", Host: "idrac.example", Template: "quiet", State: "Controls", Tone: ui.ToneNormal, Running: true},
		},
	}))

	for _, part := range []string{
		"Sealed with key 7f3a9c21", "2 servers · 1 running", `href="/settings/servers?new"`, "no password",
		`action="/settings/servers/r730xd/test"`, `href="/settings/servers/r640-nas"`, "Test · r730xd", "Firmware 2.86",
		"Inlet Temp", "21 °C", "gpsu server add",
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, `action="/settings/servers/r640-nas/test"`)
	assert.NotContains(t, html, "alertdialog")

	empty := uitest.Render(t, ServersPage(Servers{
		Removing: &ServerRow{Name: "r730xd"}, CSRFToken: "token", Tabs: nil, Rows: nil,
	}))
	assert.Contains(t, empty, "No servers yet.")
	assert.Contains(t, empty, `action="/settings/servers/r730xd/remove"`)
	assert.Contains(t, empty, "Type r730xd to confirm")
}

// TestServerPage covers the form. A new server asks for its name and adds
// it. A stored one saves and can be removed. Its password field is
// write-only. Read sensors show a role picker each. Sensors returned to the
// defaults are sent as such.
func TestServerPage(t *testing.T) {
	t.Parallel()

	added := uitest.Render(t, ServerPage(ServerForm{
		Banner: "Starts once added", CSRFToken: "token", New: true, Privilege: "administrator", SensorText: "Defaults.",
		Privileges: []Option{{Value: "administrator", Label: "Administrator"}},
		Limits:     []LimitField{{Key: "minPercent", Label: "Slowest fan speed", Default: "10", Unit: "%"}},
		Defaults:   ServerDefaults{CipherSuites: "17,3", Timeout: "2s", Interval: "5s"},
	}))

	for _, part := range []string{
		`action="/settings/servers"`, `name="name"`, "Choose a template", `placeholder="10"`, "Slowest fan speed",
		`value="administrator" checked`, "Typed here · sealed with the seal key", `name="sensors" value="keep"`,
		"Add server",
	} {
		assert.Contains(t, added, part)
	}

	assert.NotContains(t, added, "Remove server")
	assert.NotContains(t, added, "Read sensors")

	stored := uitest.Render(t, ServerPage(ServerForm{
		Name: "r730xd", Host: "idrac.example", Template: "quiet", Sealed: true, Running: true, CSRFToken: "token",
		Templates: []Option{{Value: "quiet", Label: "quiet"}},
		Sensors:   []SensorChoice{{Number: "0x04", Name: "Inlet Temp", Reading: "21 °C", Role: "inlet"}},
	}))

	for _, part := range []string{
		`action="/settings/servers/r730xd"`, "Remove server", "Read sensors", "Sealed · enter a new password",
		`name="role-0x04"`, `<option value="inlet" selected>`, `name="sensors" value="picked"`,
		`value="0x04|Inlet Temp|21 °C"`, `<option value="quiet" selected>`, "Save changes",
	} {
		assert.Contains(t, stored, part)
	}

	reset := uitest.Render(t, ServerPage(ServerForm{Name: "r730xd", ResetSensors: true, SensorText: "Save to use them."}))
	assert.Contains(t, reset, `name="sensors" value="default"`)
	assert.NotContains(t, reset, "Read sensors", "a server that does not run cannot read its sensors")
}
