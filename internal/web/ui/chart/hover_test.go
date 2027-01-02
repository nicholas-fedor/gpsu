// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestHoverAreas covers a chart's hover areas. Each marker sits on its own
// line's axis. A series without a reading at a time shows a dash and no
// marker. The areas tile the plotting area. Beside its cursor, a panel sits
// right of it in the left half and left of it in the right half. In a narrow
// plot, the panels slide from the chart's left edge to its right edge.
func TestHoverAreas(t *testing.T) {
	t.Parallel()

	chart := testChart()
	chart.ID = "w1"
	chart.Lines[1].Points = chart.Lines[1].Points[1:]
	p := chart.layout()

	assert.Equal(t, "chart-w1-legend", p.legend.id)
	require.Len(t, p.legend.rows, 2)
	assert.True(t, p.legend.rows[1].dashed)

	first := p.hovers[0]
	assert.Equal(t, []string{"40°C", noValue}, first.values, "the fan has no reading at midnight")
	require.Len(t, first.markers, 1)
	assert.InDelta(t, p.frame.y(40, p.axisOf("°C")), first.markers[0].y, 1e-9)

	second := p.hovers[1]
	require.Len(t, second.markers, 2)
	assert.InDelta(t, p.frame.y(12, p.axisOf("%")), second.markers[1].y, 1e-9, "the fan's marker is on the percent axis")

	assert.Zero(t, first.x)

	for i := 1; i < len(p.hovers); i++ {
		assert.InDelta(t, p.hovers[i-1].x+p.hovers[i-1].width, p.hovers[i].x, 1e-9, "areas leave no gap")
	}

	last := p.hovers[len(p.hovers)-1]
	assert.InDelta(t, 100, last.x+last.width, 1e-9)
	assert.InDelta(t, panelGap, first.panelBeside, 1e-9)
	assert.InDelta(t, -panelGap-p.legend.width, last.panelBeside, 1e-9)
}

// TestHoverPanels covers where hover panels stand at every width. Each one
// stays inside the chart, both beside its cursor and sliding across. One with a
// very long label slides in a wide chart too.
func TestHoverPanels(t *testing.T) {
	t.Parallel()

	const before, after = 44.0, 64.0

	columns := make([]hoverColumn, 0, 101)
	for cursor := range 101 {
		columns = append(columns, hoverColumn{
			heading: "Wed 2026-10-21 00:00", values: []string{"40°C"}, markers: nil, cursor: float64(cursor),
		})
	}

	for _, label := range []string{"Policy target", strings.Repeat("x", 90)} {
		shared, areas := hovers("legend", []legendRow{{label: label, color: ColorFan, dashed: true}}, columns,
			before, after)

		for plot := math.Ceil(shared.width - before - after); plot < 1600; plot++ {
			for _, spot := range areas {
				left := before + plot*spot.cursor/100 + spot.panelAcross
				if plot >= shared.fit.width {
					left = before + plot*spot.cursor/100 + spot.panelBeside
				}

				require.GreaterOrEqual(t, left, -1e-9, "a plot %v wide at %v%%", plot, spot.cursor)
				require.LessOrEqual(t, left+shared.width, before+plot+after+1e-9, "a plot %v wide at %v%%", plot, spot.cursor)
			}
		}
	}
}

// TestHoverSample covers a chart with more points than it may have hover areas.
// It keeps an even sample with the first and last points. A chart without a
// limit has an area at each. A sparkline has none.
func TestHoverSample(t *testing.T) {
	t.Parallel()

	chart := Chart{
		From: start, To: start.Add(300 * time.Minute), Location: time.UTC, Step: time.Minute, Height: 200,
		Lines: []Line{{Label: "Inlet", Unit: "°C", Color: ColorInlet, Points: nil, Dashed: false}},
	}

	for i := range 300 {
		chart.Lines[0].Points = append(chart.Lines[0].Points, Point{
			Time: start.Add(time.Duration(i) * time.Minute), Min: 20, Avg: 21, Max: 22,
		})
	}

	assert.Len(t, chart.layout().hovers, 300)

	chart.MostHovers = 42
	p := chart.layout()
	assert.Len(t, p.hovers, 42)
	assert.Equal(t, "Wed 2026-10-21 00:00", p.hovers[0].heading)
	assert.Equal(t, "Wed 2026-10-21 04:59", p.hovers[len(p.hovers)-1].heading)

	chart.Bare = true
	assert.Empty(t, chart.layout().hovers)
	assert.NotContains(t, uitest.Render(t, SVG(chart, "Recent values")), "<use")

	assert.Equal(t, []time.Time{start}, sample([]time.Time{start, start.Add(time.Hour)}, 1))
}

// TestHoverSVG covers the drawn hover areas. The legend is drawn once and
// each panel refers to it. Only the areas take the pointer.
func TestHoverSVG(t *testing.T) {
	t.Parallel()

	chart := testChart()
	chart.ID = "w1"

	svg := uitest.Render(t, SVG(chart, "Last 24 hours"))
	assert.Equal(t, 1, strings.Count(svg, `<g id="chart-w1-legend"`))
	assert.Equal(t, 21, strings.Count(svg, `<use href="#chart-w1-legend">`))
	assert.Equal(t, 21, strings.Count(svg, `class="pointer-events-none opacity-0 [.group:hover_&]:opacity-100"`))
	assert.Equal(t, 1, strings.Count(svg, "_.beside]:"), "the classes that depend on the width stand once")
	assert.Contains(t, svg, `class="fill-series-fan stroke-surface"`)
	assert.Contains(t, svg, `>Fan speed</text>`)
}
