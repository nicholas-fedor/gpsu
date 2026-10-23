// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package layout

import (
	"html"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestLive covers a live update. Each partial targets its server's parts of
// the page. Tiles are left alone when the update has none.
func TestLive(t *testing.T) {
	t.Parallel()

	update := LiveUpdate{
		Server:  "r730xd",
		Nav:     NavServer{Name: "r730xd", Status: "12%", Tone: ui.ToneNormal},
		Control: ui.ControlView{Server: "r730xd", Label: "Curve · 12%", Detail: "56 °C", Tone: ui.ToneNormal},
		AsOf:    "12:00:05",
		Tiles:   []ui.Tile{{Label: "Inlet", Value: "22", Unit: "°C"}},
	}

	page := uitest.Render(t, Live(update))

	for _, target := range []string{
		"[data-nav-status='r730xd']", "[data-control='r730xd']", "[data-control-badge='r730xd']",
		"[data-tiles='r730xd']", "[data-as-of]",
	} {
		assert.Contains(t, page, `<hx-partial hx-target="`+html.EscapeString(target)+`" hx-swap="innerHTML">`)
	}

	assert.NotContains(t, page, "hx-swap-oob")

	assert.Contains(t, page, "Curve · 12%")
	assert.Contains(t, page, "Inlet")
	assert.Contains(t, page, "12:00:05")

	update.Tiles = nil
	assert.NotContains(t, uitest.Render(t, Live(update)), "data-tiles", "a page without tiles gets none")
}
