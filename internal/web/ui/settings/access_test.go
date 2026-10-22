// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestAccessPage covers the Access page. Each kind of cell draws: a switch,
// a select, and text the role decides. The limits keep their bounds. The
// reset form warns what it does.
func TestAccessPage(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, AccessPage(Access{
		CSRFToken: "token", Changed: true, Tabs: []Tab{{Label: "Access", Href: "/settings/access", Active: true}},
		Groups: []Group{{Label: "Dashboards", Rows: []Row{
			{
				ID: "share", Label: "Share dashboards", Tip: "Shared dashboards show to every role that may see them.",
				Viewer:   Cell{Kind: CellSwitch, Name: "viewer.shareDashboards", On: true},
				Operator: Cell{Kind: CellFixed, Text: "Always"},
			},
			{
				ID: "range", Label: "Longest range",
				Viewer: Cell{Kind: CellSelect, Name: "viewer.range", Value: "24h", Options: []Option{
					{Value: "1h", Label: "1 hour"}, {Value: "24h", Label: "24 hours"},
				}},
				Operator: Cell{Kind: CellSwitch, Name: "operator.x"},
			},
		}}},
		Limits: []Limit{{Name: "dashboards", Label: "Dashboards per user", Value: 5, Max: 50}},
	}))

	for _, part := range []string{
		`name="_csrf" value="token"`, "Changed from the defaults", ">Dashboards<", `popovertarget="tip-share"`,
		`name="viewer.shareDashboards" value="on" checked`, `<option value="24h" selected>24 hours</option>`,
		"· set by role", `name="dashboards" value="5" min="1" max="50"`, `action="/settings/access/reset"`,
		"Each role goes back to its locked-down defaults.",
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, `name="operator.x" value="on" checked`)
}
