// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestDashboardsPage covers the Dashboards page. Each built-in dashboard has
// a switch that is on while it is offered. The start page select picks the
// current choice.
func TestDashboardsPage(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, DashboardsPage(Dashboards{
		Notice: "Dashboard choices saved.", Error: "", CSRFToken: "token", Start: "d1",
		Tabs: []Tab{{Label: "Dashboards", Href: "/settings/dashboards", Active: true}},
		BuiltIns: []Offer{
			{ID: "default-1h", Name: "Last hour", Offered: true}, {ID: "default-6h", Name: "Last 6 hours", Offered: false},
		},
		Starts: []Option{{Value: "default-1h", Label: "Last hour"}, {Value: "d1", Label: "Fleet · Shared"}},
	}))

	for _, part := range []string{
		"Dashboard choices saved.", `action="/settings/dashboards"`, `name="_csrf" value="token"`,
		`name="offered" value="default-1h" checked aria-label="Offer Last hour"`,
		`name="offered" value="default-6h" aria-label="Offer Last 6 hours"`,
		`<option value="d1" selected>Fleet · Shared</option>`, `popovertarget="tip-start"`,
	} {
		assert.Contains(t, html, part)
	}
}
