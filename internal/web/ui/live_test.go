// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"html"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestLive covers a live update: each fragment targets its server's parts of
// the page, and tiles are left alone when the update has none.
func TestLive(t *testing.T) {
	t.Parallel()

	update := LiveUpdate{
		Server:  "r730xd",
		Nav:     NavServer{Name: "r730xd", Status: "12%", Tone: ToneNormal},
		Control: ControlView{Server: "r730xd", Label: "Curve · 12%", Detail: "56 °C", Tone: ToneNormal},
		AsOf:    "12:00:05",
		Tiles:   []Tile{{Label: "Inlet", Value: "22", Unit: "°C"}},
	}

	page := render(t, Live(update))

	for _, target := range []string{
		"innerHTML:[data-nav-status='r730xd']", "innerHTML:[data-control='r730xd']",
		"innerHTML:[data-control-badge='r730xd']", "innerHTML:[data-tiles='r730xd']", "innerHTML:[data-as-of]",
	} {
		assert.Contains(t, page, `hx-swap-oob="`+html.EscapeString(target)+`"`)
	}

	assert.Contains(t, page, "Curve · 12%")
	assert.Contains(t, page, "Inlet")
	assert.Contains(t, page, "12:00:05")

	update.Tiles = nil
	assert.NotContains(t, render(t, Live(update)), "data-tiles", "a page without tiles gets none")
}
