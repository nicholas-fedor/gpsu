// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// render renders a component to a string.
//
// Parameters:
//   - t: the test.
//   - component: the component.
//
// Returns:
//   - string: the HTML.
func render(t *testing.T, component templ.Component) string {
	t.Helper()

	var html strings.Builder

	require.NoError(t, component.Render(t.Context(), &html))

	return html.String()
}

// start is the first time of the test charts.
var start = time.Date(2026, time.October, 21, 0, 0, 0, 0, time.UTC)

// testChart is a day of hourly control temperatures and fan speeds, with
// the readings between 10:00 and 13:00 missing.
//
// Returns:
//   - Chart: the chart.
func testChart() Chart {
	chart := Chart{
		From: start, To: start.Add(24 * time.Hour), Location: time.UTC, Step: time.Hour, Width: 600, Height: 200,
		Lines: []Line{
			{Label: "Control", Unit: "°C", Color: ColorText, Points: nil, Dashed: false},
			{Label: "Fan speed", Unit: "%", Color: ColorFan, Points: nil, Dashed: true},
		},
	}

	for hour := range 24 {
		if hour >= 10 && hour < 13 {
			continue
		}

		at := start.Add(time.Duration(hour) * time.Hour)
		value := 40 + float64(hour)
		chart.Lines[0].Points = append(chart.Lines[0].Points, Point{Time: at, Min: value - 1, Avg: value, Max: value + 1})
		chart.Lines[1].Points = append(chart.Lines[1].Points, Point{Time: at, Min: 10, Avg: 12, Max: 14})
	}

	return chart
}

// TestNiceScale covers axis ranges widened to round ticks, and a flat range
// opened up.
func TestNiceScale(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		low, high, bottom, top, step float64
	}{
		{40, 63, 40, 70, 10},
		{0.12, 0.31, 0.1, 0.35, 0.05},
		{3480, 8010, 2000, 10000, 2000},
		{50, 50, 49, 51, 0.5},
	} {
		bottom, top, step := niceScale(test.low, test.high)
		assert.InDelta(t, test.bottom, bottom, 1e-9, "%+v", test)
		assert.InDelta(t, test.top, top, 1e-9, "%+v", test)
		assert.InDelta(t, test.step, step, 1e-9, "%+v", test)
	}
}

// TestFormatValue covers values shown with only the decimals they need.
func TestFormatValue(t *testing.T) {
	t.Parallel()

	for value, text := range map[float64]string{
		112.4: "112", 56.26: "56.3", 40: "40", 0.25: "0.25", 0.1: "0.1", -0.001: "0", 3600: "3600",
	} {
		assert.Equal(t, text, FormatValue(value), "%+v", value)
	}
}

// TestLayout covers a chart's geometry: an axis per unit with the second on
// the right, lines that break where readings are missing, and a hover slot
// per step that holds readings.
func TestLayout(t *testing.T) {
	t.Parallel()

	chart := testChart()
	p := chart.layout()

	require.Len(t, p.axes, 2)
	assert.Equal(t, "°C", p.axes[0].unit)
	assert.InDelta(t, 0, p.axes[1].min, 0, "a percentage spans 0 to 100%")
	assert.InDelta(t, 100, p.axes[1].max, 0)
	assert.Less(t, p.axes[0].x, p.left)
	assert.Greater(t, p.axes[1].x, p.right)
	assert.NotEmpty(t, p.grid)

	require.Len(t, p.lines, 2)
	assert.Equal(t, 2, strings.Count(p.lines[0].path, "M"), "the gap starts a new line")
	assert.True(t, p.lines[1].dashed)
	assert.Empty(t, p.lines[0].band)

	require.Len(t, p.slots, 21)
	assert.Contains(t, p.slots[0].tip, "Wed 2026-10-21 00:00")
	assert.Contains(t, p.slots[0].tip, "Control: 40°C")

	require.Len(t, p.times, timeLabels+1)
	assert.Equal(t, "00:00", p.times[0].text)
	assert.Equal(t, "04:00", p.times[1].text)

	chart.Band = true
	banded := chart.layout()
	assert.NotEmpty(t, banded.lines[0].band)
	assert.Less(t, banded.axes[0].min, p.axes[0].min, "the band widens the axis")
}

// TestLayoutUnusual covers charts with no readings, more units than axes, and
// labels for longer ranges and a 12-hour clock.
func TestLayoutUnusual(t *testing.T) {
	t.Parallel()

	empty := Chart{From: start, To: start, Location: nil, Lines: nil, Step: time.Hour, Width: 600, Height: 200}
	p := empty.layout()
	assert.Empty(t, p.axes)
	assert.Empty(t, p.times)

	many := testChart()
	for _, unit := range []string{"W", "RPM", "s"} {
		many.Lines = append(many.Lines, Line{
			Label: unit, Unit: unit, Color: "unknown", Dashed: false,
			Points: []Point{{Time: start, Min: 1, Avg: 1, Max: 1}},
		})
	}

	p = many.layout()
	require.Len(t, p.axes, maxAxes)
	assert.Empty(t, p.lines[len(p.lines)-1].path, "a unit past the last axis is not drawn")
	assert.Equal(t, palette[ColorText], classesOf("unknown"))

	chart := testChart()
	chart.Clock12 = true
	assert.Equal(t, "3:00 PM", chart.formatTime(start.Add(15*time.Hour), time.Hour))

	chart.Location, chart.Clock12 = nil, false
	assert.Equal(t, "Wed 00:00", chart.formatTime(start, 7*24*time.Hour))
	assert.Equal(t, "10-21", chart.formatTime(start, 30*24*time.Hour))
}

// TestSVG covers the drawn chart: the axes, the paths in their colors,
// the hover tooltips, and the legend.
func TestSVG(t *testing.T) {
	t.Parallel()

	chart := testChart()
	chart.Band = true

	svg := render(t, SVG(chart, "Last 24 hours"))
	assert.Contains(t, svg, `aria-label="Last 24 hours"`)
	assert.Contains(t, svg, `viewBox="0 0 600 200"`)
	assert.Contains(t, svg, "stroke-series-fan")
	assert.Contains(t, svg, `stroke-dasharray="5 4"`)
	assert.Contains(t, svg, "<polygon")
	assert.Contains(t, svg, "<title>")
	assert.NotContains(t, svg, "style=", "no inline styles under the content security policy")

	legend := render(t, Legend(chart))
	assert.Contains(t, legend, "Fan speed")
	assert.Contains(t, legend, "bg-series-fan")
}
