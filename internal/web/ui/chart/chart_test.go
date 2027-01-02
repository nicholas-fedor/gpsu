// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// start is the first time of the test charts.
var start = time.Date(2026, time.October, 21, 0, 0, 0, 0, time.UTC)

// testChart is a day of hourly control temperatures and fan speeds. The
// readings between 10:00 and 13:00 are missing.
//
// Returns:
//   - Chart: the chart.
func testChart() Chart {
	chart := Chart{
		From: start, To: start.Add(24 * time.Hour), Location: time.UTC, Step: time.Hour, Height: 200,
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

// TestFormatValue covers values shown with only the decimals they need.
func TestFormatValue(t *testing.T) {
	t.Parallel()

	for value, text := range map[float64]string{
		112.4: "112", 56.26: "56.3", 40: "40", 0.25: "0.25", 0.1: "0.1", -0.001: "0", 3600: "3600",
	} {
		assert.Equal(t, text, FormatValue(value), "%+v", value)
	}
}

// TestLayout covers a chart's geometry. Each unit gets an axis. The first one's
// labels end beside the plot. The second's start there. Lines break where
// readings are missing. Each step with readings gets a hover slot.
func TestLayout(t *testing.T) {
	t.Parallel()

	chart := testChart()
	p := chart.layout()

	require.Len(t, p.axes, 2)
	assert.Equal(t, "°C", p.axes[0].unit)
	assert.InDelta(t, 0, p.axes[1].min, 0, "a percentage spans 0 to 100%")
	assert.InDelta(t, 100, p.axes[1].max, 0)
	assert.Equal(t, anchorEnd, p.axes[0].anchor)
	assert.InDelta(t, p.axes[0].width-labelGap, p.axes[0].labelX(), 1e-9)
	assert.Equal(t, anchorStart, p.axes[1].anchor)
	assert.InDelta(t, labelGap, p.axes[1].labelX(), 1e-9)
	assert.InDelta(t, minAxisWidth, p.axes[0].width, 1e-9, "short labels leave an axis its usual width")
	assert.InDelta(t, p.frame.bottom, p.axes[0].ticks[0].y, 1e-9)
	assert.InDelta(t, p.frame.top, p.axes[0].ticks[len(p.axes[0].ticks)-1].y, 1e-9)

	require.Len(t, p.lines, 2)
	assert.Equal(t, 2, strings.Count(p.lines[0].path, "M"), "the gap starts a new line")
	assert.True(t, p.lines[1].dashed)
	assert.Empty(t, p.lines[0].band)

	require.Len(t, p.hovers, 21)
	assert.Equal(t, "Wed 2026-10-21 00:00", p.hovers[0].heading)
	assert.Equal(t, "40°C", p.hovers[0].values[0])

	chart.Band = true
	banded := chart.layout()
	assert.Equal(t, 2, strings.Count(banded.lines[0].band, "M"), "the gap starts a new band")
	assert.Equal(t, 2, strings.Count(banded.lines[0].band, "Z"))
	assert.Empty(t, banded.lines[0].lone)
	assert.Less(t, banded.axes[0].min, p.axes[0].min, "the band widens the axis")
}

// TestLayoutUnusual covers a chart without readings and one with more units than
// axes.
func TestLayoutUnusual(t *testing.T) {
	t.Parallel()

	empty := Chart{From: start, To: start, Location: nil, Lines: nil, Step: time.Hour, Height: 200}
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
}

// TestSVG covers the drawn chart with its axes and colored paths. A fan
// speed is dashed and draws heavier than a temperature. Each line is named at
// its right end in its color, and below the plot for a narrow chart. The top and
// bottom grid lines are solid and the ones between are dotted. Only the lines are
// stretched to the chart's width, and they keep their own. It also checks the
// hover tooltips. A legend without shades draws nothing.
func TestSVG(t *testing.T) {
	t.Parallel()

	chart := testChart()
	chart.Band = true

	svg := uitest.Render(t, SVG(chart, "Last 24 hours"))
	assert.Contains(t, svg, `aria-label="Last 24 hours"`)
	assert.Equal(t, 1, strings.Count(svg, "viewBox="), "only the lines are stretched")
	assert.Contains(t, svg, `<svg viewBox="0 0 100 200.0" preserveAspectRatio="none" width="100%" height="200.0"`)
	assert.Equal(t, 2, strings.Count(svg, `vector-effect="non-scaling-stroke"`))
	assert.Contains(t, svg, "stroke-series-fan")
	assert.Contains(t, svg, `stroke-dasharray="6 4"`)
	assert.Contains(t, svg, `stroke-width="1.75" stroke-linejoin="round" vector-effect="non-scaling-stroke" class="stroke-series-fan" stroke-dasharray="6 4"`)
	assert.Contains(t, svg, `class="fill-series-fan uppercase">Fan speed</text>`)
	assert.Contains(t, svg, `</svg> Fan speed</li>`, "a narrow chart names its lines below the plot")
	assert.Contains(t, svg, `stroke-dasharray="1 5"`)
	assert.Equal(t, 2, strings.Count(svg, `class="stroke-border"></line>`), "the top and bottom grid lines are solid")
	assert.Equal(t, 2, strings.Count(svg, `Z" class="fill-`), "each series has a band")
	assert.Contains(t, svg, `<use href="#chart--legend">`)
	assert.Contains(t, svg, "[.group:hover_&]:opacity-100")
	assert.Contains(t, svg, `<g tabindex="-1" class="outline-none @min-`, "a tap hovers an area in Safari on iOS and draws no outline")
	assert.NotContains(t, svg, "<title>", "the hover panel replaces the native tooltip")
	assert.NotContains(t, svg, "style=", "no inline styles under the content security policy")

	assert.Empty(t, uitest.Render(t, Legend(chart)))

	chart.Bare = true
	svg = uitest.Render(t, SVG(chart, "Recent values"))
	assert.NotContains(t, svg, "<text", "a sparkline has no text")
	assert.NotContains(t, svg, "<ul")
}

// TestLimits covers a limit's line. It is dashed in the critical color and
// named at its right end. The axis reaches it however far it lies from the
// readings. A limit without a series of its unit draws nothing. Neither does
// one of a sparkline.
func TestLimits(t *testing.T) {
	t.Parallel()

	chart := testChart()
	chart.Limits = []Limit{
		{Label: "Control limit", Unit: "°C", Value: 95}, {Label: "Lost", Unit: " W", Value: 300},
	}

	geometry := chart.layout()
	require.Len(t, geometry.limits, 1)
	assert.GreaterOrEqual(t, geometry.limits[0].y, geometry.frame.top)
	assert.Less(t, geometry.limits[0].y, geometry.frame.y(63, &geometry.axes[0]), "above the highest reading")
	require.Len(t, geometry.ends, 3, "two series and one limit")
	assert.Equal(t, "Control limit", geometry.ends[0].label)

	svg := uitest.Render(t, SVG(chart, "Last 24 hours"))
	assert.Contains(t, svg, `stroke-dasharray="4 4" class="stroke-critical"`)
	assert.Contains(t, svg, `class="fill-critical uppercase">Control limit</text>`)
	assert.NotContains(t, svg, "Lost")

	chart.Bare = true
	assert.Empty(t, chart.layout().limits)
}
