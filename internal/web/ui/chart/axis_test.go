// Copyright (c) Nicholas Fedor 2027 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

// TestLongLabels covers a chart whose axis labels or names are longer than
// usual. Their columns widen to hold them.
func TestLongLabels(t *testing.T) {
	t.Parallel()

	chart := testChart()
	assert.InDelta(t, minEndsWidth, chart.layout().endsWidth, 1e-9)

	chart.Lines = append(chart.Lines, Line{
		Label: "Fan System Board Fan 1", Unit: " RPM", Color: ColorPower, Dashed: false,
		Points: []Point{{Time: start, Min: 9000, Avg: 12000, Max: 15000}},
	})

	p := chart.layout()
	require.Len(t, p.axes, 3)
	assert.GreaterOrEqual(t, p.axes[2].width, labelGap+textWidth("12000 RPM"))
	assert.InDelta(t, labelGap+textWidth("Fan System Board Fan 1"), p.endsWidth, 1e-9)
}
