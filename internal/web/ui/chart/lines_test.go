// Copyright (c) Nicholas Fedor 2027 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestLoneReading covers a reading with others missing on both sides. A square
// marks it, over a bar from its minimum to its maximum when the chart shows
// bands. A sparkline marks it too. So does a series with only one reading.
func TestLoneReading(t *testing.T) {
	t.Parallel()

	chart := testChart()
	chart.Lines = chart.Lines[:1]
	line := &chart.Lines[0]
	chart.Step = 30 * time.Minute

	// The readings lie an hour apart. Three hours without any is a gap.
	line.Points = slices.DeleteFunc(line.Points, func(point Point) bool {
		hour := point.Time.Sub(start).Hours()

		return hour > 8 && hour < 15
	})
	line.Points = slices.Insert(line.Points, 9, Point{
		Time: start.Add(11*time.Hour + 30*time.Minute), Min: 45, Avg: 50, Max: 60,
	})

	p := chart.layout()
	require.Len(t, p.lines[0].lone, 1)

	lone := p.lines[0].lone[0]
	scale := p.axisOf("°C")
	assert.InDelta(t, 100*11.75/24, lone.x, 1e-9)
	assert.InDelta(t, p.frame.y(50, scale), lone.y, 1e-9)
	assert.InDelta(t, 0, lone.bottom-lone.top, 1e-9, "a chart without bands draws no bar")

	svg := uitest.Render(t, SVG(chart, "Last 24 hours"))
	assert.Equal(t, 1, strings.Count(svg, `width="3.0" height="3.0" stroke-width="0" class="fill-text"`))
	assert.NotContains(t, svg, `class="fill-text opacity-15"`)

	chart.Band = true
	p = chart.layout()
	scale = p.axisOf("°C")
	lone = p.lines[0].lone[0]
	assert.InDelta(t, p.frame.y(60, scale), lone.top, 1e-9)
	assert.InDelta(t, p.frame.y(45, scale), lone.bottom, 1e-9)
	assert.Equal(t, 2, strings.Count(p.lines[0].band, "M"), "the band leaves the lone reading out")

	chart.Bare = true
	assert.Contains(t, uitest.Render(t, SVG(chart, "Recent values")), `width="3.0" height="3.0"`)

	line.Points = line.Points[:1]
	p = chart.layout()
	assert.Len(t, p.lines[0].lone, 1)
	assert.Empty(t, p.lines[0].path)
	assert.Empty(t, p.lines[0].band)

	chart.Bare = false
	assert.Len(t, chart.layout().names, 1, "a lone reading's series is named")
}

// TestRunsOf covers splitting points at gaps. No points have no runs.
func TestRunsOf(t *testing.T) {
	t.Parallel()

	assert.Empty(t, runsOf(nil, time.Hour))

	runs := runsOf(testChart().Lines[0].Points, time.Hour)
	require.Len(t, runs, 2)
	assert.Len(t, runs[0], 10)
	assert.Len(t, runs[1], 11)
}
