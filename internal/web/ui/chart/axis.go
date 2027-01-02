// Copyright (c) Nicholas Fedor 2027 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"math"
	"slices"
	"strings"
)

// frame is where a chart's plotting area stands in its height.
type frame struct {
	// top is its top.
	top float64

	// bottom is its bottom.
	bottom float64

	// height is the whole chart's height.
	height float64
}

// axis is one value axis with its labels in a column beside the plotting area.
type axis struct {
	// unit is its unit.
	unit string

	// anchor is the end of its labels that faces the plotting area. It is
	// anchorEnd left of the area and anchorStart right of it.
	anchor string

	// ticks are its values with their grid lines' heights.
	ticks []level

	// width is the width of its column.
	width float64

	// min is the value at the bottom.
	min float64

	// max is the value at the top.
	max float64
}

// level is a text for a height in a chart.
type level struct {
	// text is the text.
	text string

	// y is the height in pixels from the top.
	y float64
}

// Ends of a text that stand at its position, for text-anchor.
const (
	// anchorStart starts a text at its position.
	anchorStart = "start"

	// anchorMiddle centers it there.
	anchorMiddle = "middle"

	// anchorEnd ends it there.
	anchorEnd = "end"
)

// percentUnit is the unit of a percentage. Its axis always spans 0 to 100%
// so a fan speed reads in proportion to full speed.
const percentUnit = "%"

// extent returns the lowest and highest values of a unit's series and limits.
// It counts the band when it is drawn.
//
// Parameters:
//   - unit: the unit.
//
// Returns:
//   - low: the lowest value, or 0 without values.
//   - high: the highest value, or 1 without values.
//
//nolint:nonamedreturns // Same-type returns need names.
func (c *Chart) extent(unit string) (low, high float64) {
	low, high = math.Inf(1), math.Inf(-1)

	for _, line := range c.Lines {
		if line.Unit != unit {
			continue
		}

		for _, point := range line.Points {
			lowest, highest := point.Avg, point.Avg
			if c.Band {
				lowest, highest = point.Min, point.Max
			}

			low, high = math.Min(low, lowest), math.Max(high, highest)
		}
	}

	for _, limit := range c.Limits {
		if limit.Unit == unit {
			low, high = math.Min(low, limit.Value), math.Max(high, limit.Value)
		}
	}

	if math.IsInf(low, 1) {
		return 0, 1
	}

	return low, high
}

// scale returns a unit's axis. A percentage runs from 0 to 100%. Any other
// unit gets round ticks around its series' values.
//
// Parameters:
//   - unit: the unit.
//
// Returns:
//   - bottom: the bottom of the axis.
//   - top: the top of the axis.
//   - step: the distance between ticks.
//
//nolint:nonamedreturns // Same-type returns need names.
func (c *Chart) scale(unit string) (bottom, top, step float64) {
	if strings.TrimSpace(unit) == percentUnit {
		return 0, fullSpeed, fullSpeed / ticks
	}

	return niceScale(c.extent(unit))
}

// units returns the units of the chart's series in the order they first
// appear. It returns at most maxAxes.
//
// Returns:
//   - []string: the units.
func (c *Chart) units() []string {
	units := []string{}

	for _, line := range c.Lines {
		if !slices.Contains(units, line.Unit) && len(units) < maxAxes {
			units = append(units, line.Unit)
		}
	}

	return units
}

// axisOf returns the axis of a unit.
//
// Parameters:
//   - unit: the unit.
//
// Returns:
//   - *axis: the axis, or nil for a unit past the last axis.
func (p *plot) axisOf(unit string) *axis {
	for i := range p.axes {
		if p.axes[i].unit == unit {
			return &p.axes[i]
		}
	}

	return nil
}

// sides returns the room beside the plotting area, without the lines' names.
//
// Returns:
//   - before: the room left of it in pixels.
//   - after: the room right of it in pixels.
//
//nolint:nonamedreturns // Same-type returns need names.
func (p *plot) sides() (before, after float64) {
	after = edgeRoom

	for i := range p.axes {
		if p.axes[i].anchor == anchorEnd {
			before += p.axes[i].width
		} else {
			after += p.axes[i].width
		}
	}

	return before, after
}

// newAxis computes a value axis with its ticks. Its column widens to hold long
// labels.
//
// Parameters:
//   - unit: its unit.
//   - anchor: the end of its labels that faces the plotting area.
//   - bottom: the value at the bottom.
//   - top: the value at the top.
//   - step: the distance between ticks.
//
// Returns:
//   - axis: the axis.
func (f *frame) newAxis(unit, anchor string, bottom, top, step float64) axis {
	scale := axis{unit: unit, anchor: anchor, ticks: nil, width: minAxisWidth, min: bottom, max: top}

	for value := bottom; value <= top+step/halves; value += step {
		text := FormatValue(value) + unit

		scale.ticks = append(scale.ticks, level{text: text, y: f.y(value, &scale)})
		scale.width = max(scale.width, labelGap+textWidth(text))
	}

	return scale
}

// y returns the vertical position of a value on an axis.
//
// Parameters:
//   - value: the value.
//   - scale: the axis.
//
// Returns:
//   - float64: the position.
func (f *frame) y(value float64, scale *axis) float64 {
	return f.bottom - (f.bottom-f.top)*(value-scale.min)/(scale.max-scale.min)
}

// labelX returns where an axis' labels stand in its column.
//
// Returns:
//   - float64: the position in pixels.
func (a *axis) labelX() float64 {
	if a.anchor == anchorEnd {
		return a.width - labelGap
	}

	return labelGap
}

// niceScale widens a range to round tick values.
//
// Parameters:
//   - low: the lowest value.
//   - high: the highest value.
//
// Returns:
//   - bottom: the bottom of the axis.
//   - top: the top of the axis.
//   - step: the distance between ticks.
//
//nolint:nonamedreturns // Same-type returns need names.
func niceScale(low, high float64) (bottom, top, step float64) {
	if high-low < flat {
		low, high = low-1, high+1
	}

	raw := (high - low) / ticks
	magnitude := math.Pow(decade, math.Floor(math.Log10(raw)))

	step = magnitude * decade

	for _, factor := range []float64{1, 2, 2.5, 5} {
		if raw <= factor*magnitude {
			step = factor * magnitude

			break
		}
	}

	return math.Floor(low/step) * step, math.Ceil(high/step) * step, step
}
