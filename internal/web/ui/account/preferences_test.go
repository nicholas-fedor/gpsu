// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestPreferencesCard covers the preferences form. Each choice shows the
// saved value as chosen. The selects list their options. Info tips explain
// the theme and live updates.
func TestPreferencesCard(t *testing.T) {
	t.Parallel()

	form := Preferences{
		Theme: "dark", Temperature: "fahrenheit", Clock: "12h", TimeZone: "Europe/Berlin", DefaultRange: "24h",
		StartDashboard: "fleet", Live: false,
		Zones:      []Option{{Value: "", Label: "Server's time zone"}, {Value: "Europe/Berlin", Label: "Europe/Berlin"}},
		Dashboards: []Option{{Value: "", Label: "Overview"}, {Value: "fleet", Label: "Fleet"}},
		Ranges:     []Option{{Value: "1h", Label: "1 hour"}, {Value: "24h", Label: "24 hours"}},
	}

	html := uitest.Render(t, preferencesCard(form, "token"))

	for _, chosen := range []string{
		`value="dark" checked`, `value="fahrenheit" checked`, `value="12h" checked`,
		`<option value="Europe/Berlin" selected>`, `<option value="fleet" selected>`, `<option value="24h" selected>`,
	} {
		assert.Contains(t, html, chosen)
	}

	assert.NotContains(t, html, `value="light" checked`)
	assert.NotContains(t, html, `name="live" value="on" checked`)
	assert.Contains(t, html, `popovertarget="theme-tip"`)
	assert.Contains(t, html, `popovertarget="live-tip"`)
	assert.Contains(t, html, `popovertarget="defaultRange-tip"`)
	assert.Contains(t, html, `name="_csrf" value="token"`)
}
