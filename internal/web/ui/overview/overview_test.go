// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/chart"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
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

// TestPage covers the Overview. The drawn dashboard's tab is marked. A
// shared dashboard names who shared it. Each kind of widget draws. A note
// counts the widgets hidden from the user's role.
func TestPage(t *testing.T) {
	t.Parallel()

	page := View{
		Name: "Mine", SharedBy: "Sam Reyes", Hidden: 2,
		Tabs: []Tab{
			{ID: "1", Name: "Mine", Active: true, Shared: false}, {ID: "2", Name: "Team", Active: false, Shared: true},
		},
		Widgets: []Widget{
			{ID: "a", Title: "Inlet", Server: "r730xd", Width: 8, Chart: testSeries(), Notice: "1h average"},
			{ID: "b", Title: "Power", Server: "r730xd", Width: 4, Value: &Value{
				Text: "112", Unit: "W", Note: "DCMI", Spark: testSeries(),
			}},
			{ID: "c", Title: "Control", Server: "r730xd", Width: 4, Control: &ui.ControlView{
				Server: "r730xd", Label: "iDRAC", Detail: "CPU past 75 °C", Tone: ui.ToneCritical,
			}},
			{ID: "d", Title: "Events", Server: "r730xd", Width: 6, Events: []Event{
				{Time: "12:00:05", Label: "Handoff", Detail: "CPU past 75 °C", Tone: ui.ToneWarn},
			}},
			{ID: "e", Title: "Quiet", Server: "r720", Width: 6},
			{ID: "f", Title: "Fans", Server: "r720", Width: 3, Empty: "No readings yet."},
		},
	}

	html := uitest.Render(t, Page(page))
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
	assert.Contains(t, html, ui.BadgeClass(ui.ToneCritical))
	assert.Contains(t, html, "Handoff")
	assert.Contains(t, html, "No events in this time range.")
	assert.Contains(t, html, "No readings yet.")
	assert.Contains(t, html, hiddenText(2))
}

// TestSpanClass covers each widget width's classes and the whole row for
// an unknown width.
func TestSpanClass(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "col-span-12 xl:col-span-6", spanClass(6))
	assert.Equal(t, "col-span-12", spanClass(5))
}

// TestMessage covers the one short message a widget shows in place of its
// body. A widget without readings says why. An events widget without events
// says so. Any other widget has a body to draw.
func TestMessage(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "No readings yet.", (&Widget{Empty: "No readings yet."}).message())
	assert.Equal(t, "No events in this time range.", (&Widget{}).message())
	assert.Empty(t, (&Widget{Events: []Event{{Label: "Handoff"}}}).message())
	assert.Empty(t, (&Widget{Value: &Value{Text: "10"}}).message())
}

// TestMeter covers a percentage's meter. It fills to the value from the left.
// The rest is covered.
func TestMeter(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, meter(12.5))
	assert.Contains(t, html, `aria-label="12.5% of full"`)
	assert.Contains(t, html, `<rect x="12.5" width="87.5" height="1" class="fill-surface">`)
	assert.Contains(t, html, "hatch-ramp")
}

// TestHiddenText covers the note on hidden widgets for one and for more.
func TestHiddenText(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "1 widget hidden: your role may not see what it shows.", hiddenText(1))
	assert.Equal(t, "3 widgets hidden: your role may not see what they show.", hiddenText(3))
}

// TestLiveWidgets covers the live stream's widget partials. Each targets its
// widget's card and holds the card's header and body.
func TestLiveWidgets(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, LiveWidgets([]Widget{
		{ID: "w1", Title: "Inlet", Server: "r730xd", Chart: testSeries(), Width: 6},
		{ID: "w2", Title: "Power", Server: "r730xd", Value: &Value{Spark: nil, Text: "168", Unit: "W", Note: "As of 23:11"}},
	}))

	assert.Contains(t, html, `<hx-partial hx-target="[data-widget=&#39;w1&#39;]" hx-swap="innerHTML">`)
	assert.Contains(t, html, `<hx-partial hx-target="[data-widget=&#39;w2&#39;]" hx-swap="innerHTML">`)
	assert.Contains(t, html, "<svg")
	assert.Contains(t, html, "168")
	assert.Contains(t, html, "As of 23:11")
	assert.NotContains(t, html, "<section", "a partial replaces what is inside the card")

	page := uitest.Render(t, Page(View{Widgets: []Widget{{ID: "w1", Title: "Inlet", Chart: testSeries(), Width: 6}}}))
	assert.Contains(t, page, `data-widget="w1"`)
}
