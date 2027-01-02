// Copyright (c) Nicholas Fedor 2027 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNames covers the names a narrow chart lists below its plot. The lines come
// first in their own order, then the limits. A line without readings is left
// out.
func TestNames(t *testing.T) {
	t.Parallel()

	chart := testChart()
	chart.Limits = []Limit{{Label: "Control limit", Unit: "°C", Value: 75}}
	chart.Lines = append(chart.Lines, Line{Label: "Inlet", Unit: "°C", Color: ColorInlet, Points: nil, Dashed: false})

	names := chart.layout().names
	rows := make([]legendRow, 0, len(names))

	for _, name := range names {
		rows = append(rows, name.legendRow)
	}

	assert.Equal(t, []legendRow{
		{label: "Control", color: ColorText, dashed: false},
		{label: "Fan speed", color: ColorFan, dashed: true},
		{label: "Control limit", color: colorLimit, dashed: true},
	}, rows)
}

// TestSpread covers moving names apart. Two that would overlap move at least 12
// pixels apart. None falls too low. The given names keep their order and places.
func TestSpread(t *testing.T) {
	t.Parallel()

	named := func(y float64) lineName {
		return lineName{label: "", color: ColorText, dashed: false, y: y}
	}
	names := []lineName{named(178), named(20), named(21), named(180), named(100)}

	assert.Equal(t, []lineName{named(20), named(32), named(100), named(168), named(180)}, spread(names, 180))
	assert.Equal(t, []lineName{named(178), named(20), named(21), named(180), named(100)}, names)
	assert.Empty(t, spread(nil, 180))
}

// TestEndsFit covers the width from which the names stand beside the plot. A
// chart with more axes or longer names needs more room.
func TestEndsFit(t *testing.T) {
	t.Parallel()

	chart := testChart()
	assert.InDelta(t, 448, chart.layout().endsFit.width, 0)

	chart.Lines[1].Label = "Fan System Board Fan 1 Redundancy"
	assert.InDelta(t, 640, chart.layout().endsFit.width, 0)
}

// TestCrowdedNames covers a small chart with more names than its height holds.
// It is drawn taller. Every name then lies inside it, at least 12 pixels from
// the next one. The plot and the time labels keep their distance from its
// bottom. A chart with room for its names keeps its height.
func TestCrowdedNames(t *testing.T) {
	t.Parallel()

	chart := testChart()
	chart.Height = 140
	assert.InDelta(t, 140, chart.layout().frame.height, 1e-9)

	line := chart.Lines[0]
	chart.Lines = slices.Repeat([]Line{line}, 8)
	chart.Limits = slices.Repeat([]Limit{{Label: "Inlet limit", Unit: line.Unit, Value: 35}}, 3)

	p := chart.layout()
	assert.Greater(t, p.frame.height, 140.0)
	require.Len(t, p.ends, 11)
	assert.GreaterOrEqual(t, p.ends[0].y, float64(endAscent)-1e-9)
	assert.LessOrEqual(t, p.ends[10].y, p.frame.bottom+labelBaseline)
	assert.InDelta(t, marginBottom, p.frame.height-p.frame.bottom, 1e-9)
	assert.InDelta(t, timeBaseline, p.frame.height-p.times[0].label.y, 1e-9)

	for i := 1; i < len(p.ends); i++ {
		assert.GreaterOrEqual(t, p.ends[i].y-p.ends[i-1].y, float64(endSpacing)-1e-9)
	}
}
