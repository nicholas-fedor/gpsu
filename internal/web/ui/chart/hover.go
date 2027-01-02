// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"cmp"
	"slices"
	"time"
)

// hover is one hover area of a chart. Hovering it shows a cursor, a marker on
// each line, and a panel of the values there. Positions in the plotting area
// are in percent of its width.
type hover struct {
	// heading heads the panel. It is the time or the temperature.
	heading string

	// values are the panel's values in the legend's row order. A series
	// without a value there shows a dash.
	values []string

	// markers are the markers on the lines.
	markers []marker

	// x is the hover area's left edge.
	x float64

	// width is its width.
	width float64

	// cursor is where the cursor line stands.
	cursor float64

	// panelBeside moves the panel from the cursor to the side of it with more
	// room, in pixels. It applies where the panel fits beside the cursor.
	panelBeside float64

	// panelAcross moves the panel from the cursor to its place across the whole
	// chart, in pixels. The panel stands at the chart's left edge for the first
	// cursor and at its right edge for the last. It applies where the panel
	// doesn't fit beside the cursor.
	panelAcross float64
}

// marker is a dot on a line where the cursor crosses it.
type marker struct {
	// color is its line's color.
	color Color

	// y is its vertical position.
	y float64
}

// legend is the part of a hover panel every hover area shares: its box with
// each series' swatch and label. The SVG draws it once. Each area refers to
// it.
type legend struct {
	// fit is the width from which the panel fits beside the cursor.
	fit *fit

	// id names it within the page.
	id string

	// rows are the series in order.
	rows []legendRow

	// width is the panel's width.
	width float64

	// height is its height.
	height float64
}

// legendRow is the name of a line with how the line draws.
type legendRow struct {
	// label names the series.
	label string

	// color is its color.
	color Color

	// dashed draws its swatch dashed.
	dashed bool
}

// hoverColumn is one place a hover area stands, with the values there.
type hoverColumn struct {
	// heading heads the panel.
	heading string

	// values are the values in row order, or "" where a series has none.
	values []string

	// markers are the markers on the lines.
	markers []marker

	// cursor is where the cursor line stands in percent.
	cursor float64
}

// Layout of a hover panel in pixels.
const (
	// panelPad is the room inside the panel's edges.
	panelPad = 8

	// panelGap is the room between the cursor and the panel.
	panelGap = 10

	// headingBaseline is the heading's baseline from the panel's top.
	headingBaseline = 16

	// firstRow is the first row's baseline from the panel's top.
	firstRow = 34

	// rowHeight is the distance between rows.
	rowHeight = 16

	// swatchWidth is the width of a row's swatch.
	swatchWidth = 12

	// swatchGap is the room between a swatch and its label.
	swatchGap = 6

	// columnGap is the room between the labels and the values.
	columnGap = 16

	// swatchRaise lifts a swatch to the middle of its row's text.
	swatchRaise = 4

	// markerSize is the side of the square that marks each line at the
	// cursor.
	markerSize = 7
)

// noValue stands for a series without a value at a hover area.
const noValue = "–"

// rowY returns the baseline of a panel row.
//
// Parameters:
//   - row: the row's index.
//
// Returns:
//   - float64: its baseline from the panel's top.
func rowY(row int) float64 {
	return firstRow + rowHeight*float64(row)
}

// valueX returns where a panel's values end.
//
// Returns:
//   - float64: their right edge from the panel's left.
func (l *legend) valueX() float64 {
	return l.width - panelPad
}

// hovers turns columns into hover areas. The areas tile the plotting area with
// no gaps. Each panel sits right of its cursor in the left half and left of it
// in the right half. Where it doesn't fit there, it slides across the chart.
//
// Parameters:
//   - id: names the legend within the page.
//   - rows: the series.
//   - columns: the places from left to right.
//   - before: the room left of the plotting area in pixels.
//   - after: the room right of it in pixels, without the lines' names.
//
// Returns:
//   - legend: the shared part of the panels.
//   - []hover: the hover areas.
func hovers(id string, rows []legendRow, columns []hoverColumn, before, after float64) (legend, []hover) {
	labels, values, headings := 0.0, textWidth(noValue), 0.0

	for _, row := range rows {
		labels = max(labels, textWidth(row.label))
	}

	for _, column := range columns {
		headings = max(headings, textWidth(column.heading))

		for _, value := range column.values {
			values = max(values, textWidth(value))
		}
	}

	width := panelPad + max(swatchWidth+swatchGap+labels+columnGap+values, headings) + panelPad
	shared := legend{
		id: id, rows: rows, fit: fitOf(halves * (panelGap + width - min(before, after))), width: width,
		height: rowY(len(rows)-1) + panelPad,
	}

	areas := make([]hover, 0, len(columns))

	for i, column := range columns {
		left, right := 0.0, float64(wholeWidth)
		if i > 0 {
			left = (columns[i-1].cursor + column.cursor) / halves
		}

		if i < len(columns)-1 {
			right = (column.cursor + columns[i+1].cursor) / halves
		}

		beside := float64(panelGap)
		if column.cursor > wholeWidth/halves {
			beside = -panelGap - width
		}

		shown := make([]string, 0, len(column.values))

		for _, value := range column.values {
			shown = append(shown, cmp.Or(value, noValue))
		}

		areas = append(areas, hover{
			heading: column.heading, values: shown, markers: column.markers, x: left, width: right - left,
			cursor: column.cursor, panelBeside: beside,
			panelAcross: (before+after-width)*column.cursor/wholeWidth - before,
		})
	}

	return shared, areas
}

// hoverAreas computes the chart's hover areas. A chart with more points than it
// may have areas samples them evenly.
//
// Parameters:
//   - geometry: the geometry so far, with the axes.
//
// Returns:
//   - legend: the shared part of the panels.
//   - []hover: the hover areas.
func (c *Chart) hoverAreas(geometry *plot) (legend, []hover) {
	rows := make([]legendRow, 0, len(c.Lines))
	drawn := make([]*Line, 0, len(c.Lines))
	byTime := make([]map[time.Time]float64, 0, len(c.Lines))
	times := []time.Time{}

	for i := range c.Lines {
		line := &c.Lines[i]
		if geometry.axisOf(line.Unit) == nil {
			continue
		}

		rows = append(rows, line.legendRow())
		drawn = append(drawn, line)

		values := make(map[time.Time]float64, len(line.Points))
		for _, point := range line.Points {
			values[point.Time] = point.Avg
			times = append(times, point.Time)
		}

		byTime = append(byTime, values)
	}

	slices.SortFunc(times, time.Time.Compare)

	times = sample(slices.Compact(times), c.MostHovers)

	columns := make([]hoverColumn, 0, len(times))

	for _, at := range times {
		column := hoverColumn{
			heading: c.formatTime(at, 0), values: make([]string, len(drawn)), markers: nil,
			cursor: c.x(at.Add(c.Step / halves)),
		}

		for row, line := range drawn {
			value, ok := byTime[row][at]
			if !ok {
				continue
			}

			column.values[row] = FormatValue(value) + line.Unit
			column.markers = append(column.markers, marker{
				color: line.Color, y: geometry.frame.y(value, geometry.axisOf(line.Unit)),
			})
		}

		columns = append(columns, column)
	}

	before, after := geometry.sides()

	return hovers("chart-"+c.ID+"-legend", rows, columns, before, after)
}

// sample picks up to limit items spread evenly. It keeps the first and the
// last.
//
// Parameters:
//   - items: the items in order.
//   - limit: the most to keep, or 0 for all of them.
//
// Returns:
//   - []T: the picked items in order.
func sample[T any](items []T, limit int) []T {
	if len(items) <= limit || limit < 1 {
		return items
	}

	if limit == 1 {
		return items[:1]
	}

	picked := make([]T, 0, limit)
	for i := range limit {
		picked = append(picked, items[i*(len(items)-1)/(limit-1)])
	}

	return picked
}
