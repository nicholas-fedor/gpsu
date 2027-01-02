// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// testCurve returns a three-point curve that hands off at 75 °C. It runs at
// 25% at 56 °C.
//
// Returns:
//   - Curve: the curve.
func testCurve() Curve {
	return Curve{
		Now: &CurvePoint{Temp: 56, Percent: 25}, Unit: "°C",
		Points:  []CurvePoint{{Temp: 40, Percent: 10}, {Temp: 60, Percent: 30}, {Temp: 74, Percent: 100}},
		Handoff: 75, MinPercent: 10, Height: 240,
	}
}

// TestCurveExtent covers the temperatures a curve shows. The handoff and
// the operating point widen the range. An empty curve gets a default range.
func TestCurveExtent(t *testing.T) {
	t.Parallel()

	curve := testCurve()

	low, high := curve.extent()
	assert.InDelta(t, 40, low, 0)
	assert.InDelta(t, 75, high, 0, "the handoff widens the range")

	curve.Now = &CurvePoint{Temp: 30, Percent: 10}
	low, _ = curve.extent()
	assert.InDelta(t, 30, low, 0, "the operating point widens the range")

	low, high = (&Curve{}).extent()
	assert.InDelta(t, 0, low, 0)
	assert.InDelta(t, fullSpeed, high, 0)
}

// TestCurveLayout covers a curve's geometry. One line runs through its
// points from left to right. Faster speeds sit higher up. The speed axis
// spans 0 to 100%. The floor band, the handoff line, and the operating
// point each get a place.
func TestCurveLayout(t *testing.T) {
	t.Parallel()

	curve := testCurve()
	p := curve.layout()

	assert.True(t, strings.HasPrefix(p.path, "M"))
	assert.Equal(t, 2, strings.Count(p.path, "L"))
	require.Len(t, p.dots, 3)
	assert.Less(t, p.dots[0].x, p.dots[1].x)
	assert.Greater(t, p.dots[0].y, p.dots[2].y, "a faster speed sits higher")
	assert.InDelta(t, p.frame.top, p.dots[2].y, 1e-9, "full speed reaches the top")

	require.Len(t, p.speeds.ticks, 5)
	assert.Equal(t, "0%", p.speeds.ticks[0].text)
	assert.Equal(t, "100%", p.speeds.ticks[4].text)
	assert.NotEmpty(t, p.temps)
	assert.Less(t, p.temps[0].x, p.dots[0].x, "the axis starts before the curve")

	assert.Greater(t, p.floor, p.frame.top)
	assert.Less(t, p.floor, p.frame.bottom)
	assert.Greater(t, p.handoff, p.dots[2].x)
	assert.LessOrEqual(t, p.handoff, 100.0)

	require.NotNil(t, p.now)
	assert.Equal(t, "now 56\u00a0°C → 25%", p.now.text)

	empty := (&Curve{Height: 240}).layout()
	assert.Empty(t, empty.path)
	assert.Empty(t, empty.dots)
	assert.Zero(t, empty.handoff)
	assert.Nil(t, empty.now)
}

// TestCurveSVG covers the drawn curve with its title and line. It checks the
// handoff line and the operating point. It uses no inline styles.
func TestCurveSVG(t *testing.T) {
	t.Parallel()

	svg := uitest.Render(t, CurveSVG(testCurve(), "Fan speed for each control temperature"))
	assert.Contains(t, svg, `aria-label="Fan speed for each control temperature"`)
	assert.Equal(t, 1, strings.Count(svg, "viewBox="), "only the curve is stretched")
	assert.Contains(t, svg, `<svg viewBox="0 0 100 240.0" preserveAspectRatio="none" width="100%" height="240.0"`)
	assert.Contains(t, svg, "stroke-accent")
	assert.Contains(t, svg, "stroke-critical")
	assert.Contains(t, svg, "now 56\u00a0°C → 25%")
	assert.Equal(t, 3, strings.Count(svg, `stroke-width="1.25" class="fill-surface stroke-accent"`), "a square marks each point")
	assert.NotContains(t, svg, "style=", "no inline styles under the content security policy")

	assert.NotContains(t, svg, `stroke-dasharray="2 3"`, "the template curve runs, so none is drawn beneath")

	bare := uitest.Render(t, CurveSVG(Curve{Height: 240}, "Empty"))
	assert.NotContains(t, bare, "stroke-critical")
	assert.NotContains(t, bare, "now ")
}

// TestCurveSVGConfigured covers a revision that runs. The template curve
// is drawn dashed beneath it. The temperature axis covers both.
func TestCurveSVGConfigured(t *testing.T) {
	t.Parallel()

	curve := testCurve()
	curve.Configured = []CurvePoint{{Temp: 30, Percent: 20}, {Temp: 90, Percent: 80}}

	svg := uitest.Render(t, CurveSVG(curve, "Fan speed"))
	assert.Contains(t, svg, `stroke-dasharray="2 3"`)
	assert.Equal(t, 1, strings.Count(svg, `class="stroke-text-subtle" stroke-dasharray="2 3"></path>`))

	low, high := curve.extent()
	assert.InDelta(t, 30, low, 0)
	assert.InDelta(t, 90, high, 0)
}

// TestNowLabel covers where the operating point's label stands. It runs
// right of its line in the plot's left half and left of it in the right
// half. It never sits on the line. A curve without an operating point has
// no label.
func TestNowLabel(t *testing.T) {
	t.Parallel()

	curve := testCurve()
	curve.Now = &CurvePoint{Temp: curve.Points[0].Temp, Percent: curve.Points[0].Percent}
	p := curve.layout()
	require.NotNil(t, p.now)
	assert.Equal(t, "start", p.nowAnchor())
	assert.InDelta(t, nowGap, p.nowTextX(), 1e-9)

	curve.Now = &CurvePoint{Temp: 74, Percent: 90}
	p = curve.layout()
	assert.Equal(t, "end", p.nowAnchor())
	assert.InDelta(t, -nowGap, p.nowTextX(), 1e-9)

	curve.Now = nil
	p = curve.layout()
	assert.Nil(t, p.now)
}

// TestCurveHover covers hovering a curve with an ID. Each whole degree on the
// axis has an area. Its panel shows each curve's speed there. Beyond the
// ends a curve holds its first or last speed. A curve without an ID has no
// areas.
func TestCurveHover(t *testing.T) {
	t.Parallel()

	drawn := testCurve()
	assert.Empty(t, drawn.layout().hovers)

	drawn.ID, drawn.Label, drawn.ConfiguredLabel = "c", "Draft", "Current"
	drawn.Configured = []CurvePoint{{Temp: 40, Percent: 20}, {Temp: 74, Percent: 100}}
	p := drawn.layout()

	require.NotEmpty(t, p.hovers)
	assert.Equal(t, "curve-c-legend", p.legend.id)
	assert.Equal(t, []legendRow{
		{label: "Draft", color: ColorAccent, dashed: false}, {label: "Current", color: ColorSubtle, dashed: true},
	}, p.legend.rows)

	assert.InDelta(t, 20, speedAt(drawn.Points, 50), 1e-9)
	assert.InDelta(t, 20+80*10.0/34, speedAt(drawn.Configured, 50), 1e-9)
	assert.Len(t, p.hovers[0].markers, 2)

	assert.Equal(t, "10%", p.hovers[0].values[0], "below the first point the speed holds")
	assert.Equal(t, "100%", p.hovers[len(p.hovers)-1].values[0], "above the last point the speed holds")
	assert.Contains(t, uitest.Render(t, CurveSVG(drawn, "Curve")), `<use href="#curve-c-legend">`)
}
