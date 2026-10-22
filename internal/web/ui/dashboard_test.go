// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/chart"
)

// testSeries returns a two-point chart of one line.
//
// Returns:
//   - *chart.Chart: the chart.
func testSeries() *chart.Chart {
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

// TestDashboard covers the Overview: the dashboard tabs with the drawn one
// marked, who shared it, each kind of widget, and the widgets hidden from
// the user's role.
func TestDashboard(t *testing.T) {
	t.Parallel()

	page := DashboardPage{
		Name: "Mine", SharedBy: "Sam Reyes", Hidden: 2,
		Tabs: []DashboardTab{
			{ID: "1", Name: "Mine", Active: true, Shared: false}, {ID: "2", Name: "Team", Active: false, Shared: true},
		},
		Widgets: []WidgetView{
			{ID: "a", Title: "Inlet", Server: "r730xd", Width: 8, Chart: testSeries(), Notice: "1h average"},
			{ID: "b", Title: "Power", Server: "r730xd", Width: 4, Value: &ValueView{
				Text: "112", Unit: "W", Note: "DCMI", Spark: testSeries(),
			}},
			{ID: "c", Title: "Control", Server: "r730xd", Width: 4, Control: &ControlView{
				Server: "r730xd", Label: "iDRAC", Detail: "CPU past 75 °C", Tone: ToneCritical,
			}},
			{ID: "d", Title: "Events", Server: "r730xd", Width: 6, Events: []EventView{
				{Time: "12:00:05", Label: "Handoff", Detail: "CPU past 75 °C", Tone: ToneWarn},
			}},
			{ID: "e", Title: "Quiet", Server: "r720", Width: 6},
			{ID: "f", Title: "Fans", Server: "r720", Width: 3, Empty: "No readings yet."},
		},
	}

	html := render(t, Dashboard(page))
	assert.Contains(t, html, `href="/dashboards/1"`)
	assert.Equal(t, 1, strings.Count(html, `aria-current="page"`), "only the drawn dashboard is marked")
	assert.Contains(t, html, "Shared by Sam Reyes · read only")
	assert.Contains(t, html, `id="widget-a"`)
	assert.Contains(t, html, spanClass(8))
	assert.Contains(t, html, "1h average")
	assert.Contains(t, html, `aria-label="Inlet"`)
	assert.Contains(t, html, `aria-label="Recent values"`)
	assert.Contains(t, html, "DCMI")
	assert.Contains(t, html, `data-control="r730xd"`)
	assert.Contains(t, html, badgeClass(ToneCritical))
	assert.Contains(t, html, "Handoff")
	assert.Contains(t, html, "Nothing happened in this range.")
	assert.Contains(t, html, "No readings yet.")
	assert.Contains(t, html, hiddenText(2))
}

// TestSpanClass covers each widget width's classes, and the whole row for
// an unknown width.
func TestSpanClass(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "col-span-12 xl:col-span-6", spanClass(6))
	assert.Equal(t, "col-span-12", spanClass(5))
}

// TestHiddenText covers the note on hidden widgets, for one and for more.
func TestHiddenText(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "1 widget hidden: your role may not see what it shows.", hiddenText(1))
	assert.Equal(t, "3 widgets hidden: your role may not see what they show.", hiddenText(3))
}
