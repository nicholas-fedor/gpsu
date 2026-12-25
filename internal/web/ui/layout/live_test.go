// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package layout

import (
	"html"
	"strings"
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
		Nav:     NavServer{Name: "r730xd", Status: "12%", Attention: ui.ToneNormal},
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

// TestLiveServers covers the sidebar's servers on an open page. Both sidebars get
// them when a server joined or left, or when the page's servers aren't known. The
// server whose page is open stays marked. New statuses alone send nothing.
func TestLiveServers(t *testing.T) {
	t.Parallel()

	one := []NavServer{{Name: "r730xd", Status: "11%", Attention: ui.ToneNormal}}
	changed := []NavServer{{Name: "r730xd", Status: "iDRAC", Attention: ui.ToneWarn}}
	two := []NavServer{{Name: "r640", Status: "12%", Attention: ui.ToneNormal}, one[0]}

	for name, shown := range map[string][]NavServer{"not known": nil, "one joined": one, "none before": {}} {
		page := uitest.Render(t, LiveServers(shown, two, "r730xd"))

		for _, sidebar := range []string{"Main", "Menu"} {
			target := html.EscapeString("[data-nav-servers='" + sidebar + "']")
			assert.Contains(t, page, `<hx-partial hx-target="`+target+`" hx-swap="innerMorph">`, name)
			assert.Contains(t, page, `id="nav-`+sidebar+`-r640"`, name)
			assert.Regexp(t, `id="nav-`+sidebar+`-r730xd"[^>]* aria-current="page"`, page, name)
		}

		assert.Equal(t, 2, strings.Count(page, "aria-current"), name)
	}

	assert.Contains(t, uitest.Render(t, LiveServers(two, one, "")), "data-nav-servers", "one left")
	assert.Contains(t, uitest.Render(t, LiveServers(one, nil, "")), "data-nav-servers", "the last one left")
	assert.Empty(t, uitest.Render(t, LiveServers(one, changed, "")), "only the status changed")
}
