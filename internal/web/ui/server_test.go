// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/chart"
)

// TestServer covers a server's page with everything shown: the hand-off
// shortcut, an error, the confirmation, the live parts, the curve, the
// history with its ranges, the override in effect, the form, and the limits.
func TestServer(t *testing.T) {
	t.Parallel()

	page := ServerPage{
		Name: "r730xd", Summary: "Curve r730xd-legacy, read every 10 s.", Error: "the BMC refused the command",
		CSRFToken: "token", History: testSeries(),
		Curve:    &chart.Curve{Points: []chart.CurvePoint{{Temp: 40, Percent: 10}}, Width: 600, Height: 240},
		Override: &OverrideForm{Server: "r730xd", CanFixed: true, CanHandOff: true},
		Active:   &ActiveOverride{Label: "Fixed at 30%", Ends: "Ends at 13:00"},
		Confirm:  &OverrideConfirm{Question: "Set r730xd to 30% for 1 hour?", Kind: "fixed", Action: "Set 30%"},
		Control:  ControlView{Server: "r730xd", Label: "Override · 30%", Tone: ToneInfo},
		Tiles:    []Tile{{Label: "CPU", Value: "56", Unit: "°C"}},
		Limits:   []Limit{{Label: "Hand-off", Value: "75 °C"}},
		Ranges: []RangeTab{
			{Label: "1h", Href: "/servers/r730xd?range=1h", Active: true}, {Label: "24h", Href: "/servers/r730xd", Active: false},
		},
	}

	html := render(t, Server(page))

	for _, part := range []string{
		"<h1", "r730xd", "Hand to iDRAC now", `role="alert"`, "the BMC refused the command", `role="alertdialog"`,
		`data-control-badge="r730xd"`, `data-control="r730xd"`, `data-tiles="r730xd"`, page.Summary,
		`aria-label="Fan speed for each control temperature"`, `aria-label="History"`,
		`href="/servers/r730xd?range=1h"`, `aria-current="page"`, "Fixed at 30%", "Review override", "75 °C",
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, "No readings yet.")
}

// TestServerBare covers a server's page for a viewer before any reading:
// no override controls, no curve, and a note in place of the history.
func TestServerBare(t *testing.T) {
	t.Parallel()

	html := render(t, Server(ServerPage{Name: "r720", Control: ControlView{Server: "r720", Label: "iDRAC"}}))
	assert.Contains(t, html, "No readings yet.")
	assert.NotContains(t, html, "Hand to iDRAC now")
	assert.NotContains(t, html, "Review override")
	assert.NotContains(t, html, `role="alert"`)
	assert.NotContains(t, html, "<svg")
}

// TestTiles covers a reading's tile: its value and unit, the gauge against
// its hand-off limit, and its note.
func TestTiles(t *testing.T) {
	t.Parallel()

	html := render(t, Tiles([]Tile{
		{Label: "CPU", Value: "56", Unit: "°C", Note: "of 75 °C", Gauge: &Gauge{Fill: 74.67, Mark: 100}},
		{Label: "Fans", Value: "3600", Unit: "RPM"},
	}))
	assert.Contains(t, html, ">56<")
	assert.Contains(t, html, "of 75 °C")
	assert.Contains(t, html, `width="74.7"`)
	assert.Contains(t, html, `x="99.2"`)
	assert.Contains(t, html, ">3600<")
}
