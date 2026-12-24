// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/chart"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// testHistory returns an hour of inlet temperatures.
//
// Returns:
//   - *chart.Chart: the chart.
func testHistory() *chart.Chart {
	start := time.Date(2026, time.October, 21, 12, 0, 0, 0, time.UTC)

	return &chart.Chart{
		From: start, To: start.Add(time.Hour), Location: time.UTC, Step: time.Minute, Width: 600, Height: 200,
		Lines: []chart.Line{{
			Label: "Inlet", Unit: "°C", Color: chart.ColorText, Dashed: false,
			Points: []chart.Point{
				{Time: start, Min: 22, Avg: 22, Max: 22}, {Time: start.Add(time.Hour), Min: 23, Avg: 23, Max: 23},
			},
		}},
	}
}

// TestPage covers a server's page with every part shown. The header links
// to hand off to the iDRAC. An error and the confirmation show above the
// live parts. The curve and the history sit beside the override cards and
// the limits.
func TestPage(t *testing.T) {
	t.Parallel()

	page := View{
		Name: "r730xd", Summary: "Curve r730xd-legacy, read every 10 s.", Error: "the BMC refused the command",
		CSRFToken: "token", History: testHistory(),
		Curve: &CurveCard{
			Chart:   &chart.Curve{Points: []chart.CurvePoint{{Temp: 40, Percent: 10}}, Width: 600, Height: 240},
			Running: "Current curve: template", Configured: true,
		},
		Override: &OverrideForm{Server: "r730xd", CanFixed: true, CanHandOff: true},
		Active:   &ActiveOverride{Label: "Override · 30%", Ends: "Ends at 13:00"},
		Confirm:  &OverrideConfirm{Question: "Set r730xd to 30% for 1 hour?", Kind: "fixed", Action: "Set 30%"},
		Control:  ui.ControlView{Server: "r730xd", Label: "Maximum · 100%", Tone: ui.ToneCritical},
		Tiles:    []ui.Tile{{Label: "CPU", Value: "56", Unit: "°C"}},
		Limits:   []Limit{{Label: "Maximum at control temperature", Value: "75 °C"}},
		Ranges: []Range{
			{Label: "1h", Href: "/servers/r730xd?range=1h", Active: true}, {Label: "24h", Href: "/servers/r730xd", Active: false},
		},
	}

	html := uitest.Render(t, Page(page))

	for _, part := range []string{
		"<h1", "r730xd", "Hand off to iDRAC", `role="alert"`, "the BMC refused the command", `role="alertdialog"`,
		`data-control-badge="r730xd"`, `data-control="r730xd"`, `data-tiles="r730xd"`, page.Summary,
		`aria-label="Fan speed for each control temperature"`, `aria-label="History"`,
		`href="/servers/r730xd?range=1h"`, `aria-current="page"`, "Override · 30%", "Review override", "75 °C",
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, "No readings yet.")
}

// TestPageBare covers a server's page for a viewer before any reading. It
// shows no override controls and no curve. A note stands in for the history.
func TestPageBare(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, Page(View{Name: "r720", Control: ui.ControlView{Server: "r720", Label: "iDRAC"}}))
	assert.Contains(t, html, "No readings yet.")
	assert.NotContains(t, html, "Hand off to iDRAC")
	assert.NotContains(t, html, "Review override")
	assert.NotContains(t, html, `role="alert"`)
	assert.NotContains(t, html, "<svg")
}

// TestLiveHistory covers the live stream's history partial. It targets its
// server's history and redraws the chart. Without readings it says so.
func TestLiveHistory(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, LiveHistory("r730xd", &chart.Chart{
		From: time.Unix(0, 0), To: time.Unix(3600, 0), Location: time.UTC, Step: time.Minute, Width: 600,
		Height: 200, Lines: nil,
	}))
	assert.Contains(t, html, `<hx-partial hx-target="[data-history=&#39;r730xd&#39;]" hx-swap="innerHTML">`)
	assert.Contains(t, html, "<svg")

	assert.Contains(t, uitest.Render(t, LiveHistory("r730xd", nil)), "No readings yet.")
	assert.Contains(t, uitest.Render(t, Page(View{Name: "r720"})), `data-history="r720"`)
}
