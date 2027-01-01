// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"fmt"
	"slices"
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

// TestNiceScale covers axis ranges widened to round ticks and a flat range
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

// TestLayout covers a chart's geometry. Each unit gets an axis. The second
// sits on the right. Lines break where readings are missing. Each step with
// readings gets a hover slot.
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

	require.Len(t, p.hovers, 21)
	assert.Equal(t, "Wed 2026-10-21 00:00", p.hovers[0].heading)
	assert.Equal(t, "40°C", p.hovers[0].values[0])

	require.Len(t, p.times, timeLabels+1)
	assert.Equal(t, "00:00", p.times[0].text)
	assert.Equal(t, "04:00", p.times[1].text)

	chart.Band = true
	banded := chart.layout()
	assert.NotEmpty(t, banded.lines[0].band)
	assert.Less(t, banded.axes[0].min, p.axes[0].min, "the band widens the axis")
}

// TestLayoutUnusual covers unusual charts. Some have no readings or more
// units than axes. Others label longer ranges or use a 12-hour clock.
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

// TestSVG covers the drawn chart with its axes and colored paths. A fan
// speed is dashed and draws heavier than a temperature. Each line is named at
// its right end in its color. The top and bottom grid lines are solid and the
// ones between are dotted. It also checks the hover tooltips. A legend
// without shades draws nothing.
func TestSVG(t *testing.T) {
	t.Parallel()

	chart := testChart()
	chart.Band = true

	svg := uitest.Render(t, SVG(chart, "Last 24 hours"))
	assert.Contains(t, svg, `aria-label="Last 24 hours"`)
	assert.Contains(t, svg, `viewBox="0 0 600 200"`)
	assert.Contains(t, svg, "stroke-series-fan")
	assert.Contains(t, svg, `stroke-dasharray="6 4"`)
	assert.Contains(t, svg, `stroke-width="1.75" stroke-linejoin="round" class="stroke-series-fan" stroke-dasharray="6 4"`)
	assert.Contains(t, svg, `class="fill-series-fan uppercase">Fan speed</text>`)
	assert.Contains(t, svg, `stroke-dasharray="1 5"`)
	assert.Equal(t, 2, strings.Count(svg, `class="stroke-border"></line>`), "the top and bottom grid lines are solid")
	assert.Contains(t, svg, "<polygon")
	assert.Contains(t, svg, `<use href="#chart--legend">`)
	assert.Contains(t, svg, "group-hover:opacity-100")
	assert.NotContains(t, svg, "<title>", "the hover panel replaces the native tooltip")
	assert.NotContains(t, svg, "style=", "no inline styles under the content security policy")

	assert.Empty(t, uitest.Render(t, Legend(chart)))
}

// TestHatching covers a span's hatch lines. Each runs at 45 degrees inside
// the span, leaning the way its shade leans. A span without hatching gets
// none.
func TestHatching(t *testing.T) {
	t.Parallel()

	assert.Empty(t, hatching(10, 50, 0, 40, noHatch))

	for lean, want := range map[slope]float64{leanRight: -1, leanLeft: 1} {
		path := hatching(10, 50, 0, 40, lean)
		require.NotEmpty(t, path)

		for segment := range strings.SplitSeq(strings.TrimPrefix(path, "M"), "M") {
			var x1, y1, x2, y2 float64

			_, err := fmt.Sscanf(segment, "%f,%fL%f,%f", &x1, &y1, &x2, &y2)
			require.NoError(t, err, segment)
			assert.InDelta(t, want, (y2-y1)/(x2-x1), 0.05, "%s leans %v", segment, lean)

			for _, x := range []float64{x1, x2} {
				assert.GreaterOrEqual(t, x, 10-1e-9)
				assert.LessOrEqual(t, x, 50+1e-9)
			}

			for _, y := range []float64{y1, y2} {
				assert.GreaterOrEqual(t, y, -0.1)
				assert.LessOrEqual(t, y, 40.1)
			}
		}
	}
}

// TestEndLabels covers the names at the lines' right ends. They stand right
// of the plot and its axes. Two that would overlap move at least 12 units
// apart. None falls below the plot.
func TestEndLabels(t *testing.T) {
	t.Parallel()

	chart := testChart()
	chart.Lines = append(chart.Lines, Line{
		Label: "Same", Unit: "°C", Color: ColorCPU1, Dashed: false, Points: chart.Lines[0].Points,
	}, Line{
		Label: "Low", Unit: "°C", Color: ColorPower, Dashed: false,
		Points: []Point{{Time: start, Min: -500, Avg: -500, Max: -500}},
	})

	p := chart.layout()
	require.Len(t, p.ends, 4)

	for i, end := range p.ends {
		assert.Greater(t, end.label.x, p.right, end.label.text)
		assert.LessOrEqual(t, end.label.y, p.bottom+labelBaseline, end.label.text)

		if i > 0 {
			assert.GreaterOrEqual(t, end.label.y-p.ends[i-1].label.y, float64(endSpacing)-1e-9, end.label.text)
		}
	}

	assert.Empty(t, (&Chart{Bare: true, Lines: chart.Lines, From: start, To: start.Add(time.Hour), Width: 100, Height: 20}).layout().ends,
		"a sparkline names no lines")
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
	assert.GreaterOrEqual(t, geometry.limits[0].y, geometry.top)
	assert.Less(t, geometry.limits[0].y, geometry.y(63, &geometry.axes[0]), "above the highest reading")
	require.Len(t, geometry.ends, 3, "two series and one limit")
	assert.Equal(t, "Control limit", geometry.ends[0].label.text)

	svg := uitest.Render(t, SVG(chart, "Last 24 hours"))
	assert.Contains(t, svg, `stroke-dasharray="4 4" class="stroke-critical"`)
	assert.Contains(t, svg, `class="fill-critical uppercase">Control limit</text>`)
	assert.NotContains(t, svg, "Lost")

	chart.Bare = true
	assert.Empty(t, chart.layout().limits)
}

// TestCrowdedNames covers a small chart with more names than its height holds.
// It is drawn taller. Every name then lies inside it, at least 12 units from
// the next one. The plot and the time labels keep their distance from its
// bottom. A chart with room for its names keeps its height.
func TestCrowdedNames(t *testing.T) {
	t.Parallel()

	chart := testChart()
	chart.Height = 140
	assert.InDelta(t, 140, chart.layout().height, 1e-9)

	line := chart.Lines[0]
	chart.Lines = slices.Repeat([]Line{line}, 8)
	chart.Limits = slices.Repeat([]Limit{{Label: "Inlet limit", Unit: line.Unit, Value: 35}}, 3)

	p := chart.layout()
	assert.Greater(t, p.height, 140.0)
	require.Len(t, p.ends, 11)
	assert.GreaterOrEqual(t, p.ends[0].label.y, float64(endAscent)-1e-9)
	assert.LessOrEqual(t, p.ends[10].label.y, p.bottom+labelBaseline)
	assert.InDelta(t, marginBottom, p.height-p.bottom, 1e-9)
	assert.InDelta(t, timeBaseline, p.height-p.times[0].y, 1e-9)

	for i := 1; i < len(p.ends); i++ {
		assert.GreaterOrEqual(t, p.ends[i].label.y-p.ends[i-1].label.y, float64(endSpacing)-1e-9)
	}
}
