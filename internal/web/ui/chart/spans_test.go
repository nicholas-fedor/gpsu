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

// TestSpans covers shaded time. Each span draws behind the lines with its
// shade. A shade's hatching is defined once. An expected load that wasn't ramped for has dashed edges. A span
// past the chart's end is cut there. One outside the chart is left out. The
// legend lists the shades shown in a fixed order with their hatching. A chart
// without spans lists none.
func TestSpans(t *testing.T) {
	t.Parallel()

	chart := testChart()
	chart.Spans = []Span{
		{From: start.Add(20 * time.Hour), To: start.Add(26 * time.Hour), Shade: ShadeIDRAC},
		{From: start.Add(2 * time.Hour), To: start.Add(3 * time.Hour), Shade: ShadeExpected},
		{From: start.Add(time.Hour), To: start.Add(90 * time.Minute), Shade: ShadeRamped},
		{From: start.Add(-3 * time.Hour), To: start.Add(-time.Hour), Shade: ShadeRamped},
	}

	geometry := chart.layout()
	require.Len(t, geometry.spans, 3)
	assert.InDelta(t, 100, geometry.spans[0].left+geometry.spans[0].width, 1e-9, "cut at the chart's end")

	chart.ID = "w1"
	svg := uitest.Render(t, SVG(chart, "Last 24 hours"))
	assert.Equal(t, 1, strings.Count(svg, `<pattern id="chart-w1-hatch-ramped" patternUnits="userSpaceOnUse"`))
	assert.Equal(t, 2, strings.Count(svg, "<pattern"), "an expected load has no hatching")
	assert.Contains(t, svg, `<g data-shade="ramped"><rect x="4.17%" y="10.0" width="2.08%" height="166.0" fill="url(#chart-w1-hatch-ramped)">`)
	assert.Contains(t, svg, `fill="url(#chart-w1-hatch-idrac)"`)
	assert.Contains(t, svg, `stroke-opacity="0.55" class="stroke-series-fan"`)
	assert.Contains(t, svg, `stroke-opacity="0.5" class="stroke-warn"`)
	assert.Contains(t, svg, `data-shade="expected"`)
	assert.Contains(t, svg, `stroke-dasharray="3 3"`)
	assert.Less(t, strings.LastIndex(svg, "data-shade"), strings.Index(svg, "vector-effect"), "behind the lines")

	chart.ID = "my (1)"
	svg = uitest.Render(t, SVG(chart, "Last 24 hours"))
	assert.Contains(t, svg, `<pattern id="chart-my (1)-hatch-ramped"`)
	assert.Contains(t, svg, `fill="url(#chart-my%20%281%29-hatch-ramped)"`, "an ID may hold any character")

	legend := uitest.Render(t, Legend(chart))
	ramped, expected, idrac := strings.Index(legend, "Ramped ahead of load"), strings.Index(legend, "Expected load, not ramped"),
		strings.Index(legend, "iDRAC auto")
	assert.Contains(t, legend, "hatch-ramp")
	assert.Contains(t, legend, "hatch-idrac")
	assert.Positive(t, ramped)
	assert.Greater(t, expected, ramped)
	assert.Greater(t, idrac, expected)

	assert.NotContains(t, uitest.Render(t, Legend(testChart())), "Ramped")
}

// TestSpansOf covers joining marks into spans. Neighbors of one shade join.
// Another shade or an unshaded mark ends a span. So does a stretch without
// marks, after one step. Marks that usually lie further apart than a step
// still join, as those of a long reading interval do.
func TestSpansOf(t *testing.T) {
	t.Parallel()

	at := func(minutes int) time.Time { return start.Add(time.Duration(minutes) * time.Minute) }
	marks := func(shade Shade, minutes ...int) []Mark {
		list := make([]Mark, 0, len(minutes))
		for _, minute := range minutes {
			list = append(list, Mark{Time: at(minute), Shade: shade})
		}

		return list
	}

	for name, tt := range map[string]struct {
		marks []Mark
		want  []Span
	}{
		"no marks": {marks: nil, want: []Span{}},
		"unshaded": {marks: marks("", 0, 1, 2), want: []Span{}},
		"one mark": {marks: marks(ShadeIDRAC, 3), want: []Span{{From: at(3), To: at(4), Shade: ShadeIDRAC}}},
		"another shade": {
			marks: slices.Concat(marks(ShadeRamped, 0, 1), marks(ShadeExpected, 2), marks("", 3)),
			want: []Span{
				{From: at(0), To: at(2), Shade: ShadeRamped}, {From: at(2), To: at(3), Shade: ShadeExpected},
			},
		},
		"missing marks": {
			marks: marks(ShadeIDRAC, 0, 1, 2, 9, 10),
			want:  []Span{{From: at(0), To: at(3), Shade: ShadeIDRAC}, {From: at(9), To: at(11), Shade: ShadeIDRAC}},
		},
		"long interval": {
			marks: append(marks(ShadeIDRAC, 0, 2, 5, 7), marks("", 10)...),
			want:  []Span{{From: at(0), To: at(10), Shade: ShadeIDRAC}},
		},
	} {
		assert.Equal(t, tt.want, SpansOf(tt.marks, time.Minute), name)
	}
}
