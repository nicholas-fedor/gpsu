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

// TestHoverAreas covers a chart's hover areas. Each marker sits on its own
// line's axis. A series without a reading at a time shows a dash and no
// marker. The areas tile the plotting area. The panel sits right of the
// cursor and flips left near the right edge.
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
	assert.InDelta(t, p.y(40, p.axisOf("°C")), first.markers[0].y, 1e-9)

	second := p.hovers[1]
	require.Len(t, second.markers, 2)
	assert.InDelta(t, p.y(12, p.axisOf("%")), second.markers[1].y, 1e-9, "the fan's marker is on the percent axis")

	assert.InDelta(t, p.left, first.x, 1e-9)

	for i := 1; i < len(p.hovers); i++ {
		assert.InDelta(t, p.hovers[i-1].x+p.hovers[i-1].width, p.hovers[i].x, 1e-9, "areas leave no gap")
	}

	last := p.hovers[len(p.hovers)-1]
	assert.InDelta(t, p.right, last.x+last.width, 1e-9)
	assert.Greater(t, first.panelX, first.cursor, "a panel sits right of its cursor")
	assert.Less(t, last.panelX+p.legend.width, last.cursor, "a panel near the right edge flips left")
	assert.GreaterOrEqual(t, last.panelX, 0.0)
}

// TestHoverSample covers a chart with more points than fit. It keeps an even
// sample with the first and last points. A sparkline has no hover areas.
func TestHoverSample(t *testing.T) {
	t.Parallel()

	chart := Chart{
		From: start, To: start.Add(300 * time.Minute), Location: time.UTC, Step: time.Minute, Width: 600, Height: 200,
		Lines: []Line{{Label: "Inlet", Unit: "°C", Color: ColorInlet, Points: nil, Dashed: false}},
	}

	for i := range 300 {
		chart.Lines[0].Points = append(chart.Lines[0].Points, Point{
			Time: start.Add(time.Duration(i) * time.Minute), Min: 20, Avg: 21, Max: 22,
		})
	}

	p := chart.layout()
	assert.Len(t, p.hovers, int((p.right-p.left)/minHoverWidth))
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
	assert.Equal(t, 1, strings.Count(svg, `<g id="chart-w1-legend">`))
	assert.Equal(t, 21, strings.Count(svg, `<use href="#chart-w1-legend">`))
	assert.Equal(t, 21, strings.Count(svg, `class="pointer-events-none opacity-0 group-hover:opacity-100"`))
	assert.Contains(t, svg, `class="fill-series-fan stroke-surface"`)
	assert.Contains(t, svg, `>Fan speed</text>`)
}
