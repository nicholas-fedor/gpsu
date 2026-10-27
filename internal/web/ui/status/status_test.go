// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestPage covers the Status page. Each BMC connection shows its session
// and read time. Each service shows its state. Retention and the startup
// settings show as given.
func TestPage(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, Page(View{
		Summary: "gpsu v0.4.0 (2f9c1e7) · up 12 days", Startup: []Fact{{Label: "GPSU_LISTEN", Value: ":8080"}},
		Connections: []Connection{{
			Server: "r730xd", Address: "192.0.2.120", Session: "Failing", ReadTime: "1.2 s p95", Errors: "7",
			Control: "iDRAC", Tone: ui.ToneWarn,
		}},
		Services:  []Service{{Name: "Database", Detail: "sqlite · 2 ms", State: "Healthy", Tone: ui.ToneNormal}},
		Retention: []Fact{{Label: "Each reading", Value: "14 days"}},
	}))

	for _, part := range []string{
		"gpsu v0.4.0 (2f9c1e7) · up 12 days", "192.0.2.120", "Failing", ui.BadgeClass(ui.ToneWarn), "1.2 s p95",
		"sqlite · 2 ms", "Healthy", "Each reading", "14 days", "GPSU_LISTEN", ":8080",
	} {
		assert.Contains(t, html, part)
	}
}
