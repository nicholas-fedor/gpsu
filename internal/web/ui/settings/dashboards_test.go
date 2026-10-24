// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestDashboardsPage covers the Dashboards page. Each built-in dashboard has
// a switch that is on while it is enabled. The start page select picks the
// current choice.
func TestDashboardsPage(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, DashboardsPage(Dashboards{
		Notice: "Dashboard settings saved.", Error: "", CSRFToken: "token", Start: "d1",
		Tabs: []Tab{{Label: "Dashboards", Href: "/settings/dashboards", Active: true}},
		BuiltIns: []BuiltIn{
			{ID: "default-1h", Name: "Last hour", Enabled: true}, {ID: "default-6h", Name: "Last 6 hours", Enabled: false},
		},
		Starts: []Option{{Value: "default-1h", Label: "Last hour"}, {Value: "d1", Label: "Fleet · Shared"}},
	}))

	for _, part := range []string{
		"Dashboard settings saved.", `action="/settings/dashboards"`, `name="_csrf" value="token"`,
		`name="enabled" value="default-1h" checked aria-label="Enable Last hour"`,
		`name="enabled" value="default-6h" aria-label="Enable Last 6 hours"`,
		`<option value="d1" selected>Fleet · Shared</option>`, `popovertarget="tip-start"`,
	} {
		assert.Contains(t, html, part)
	}
}
