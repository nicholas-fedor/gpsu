// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"math"
	"slices"
	"time"
	"unicode/utf8"
)

// hover is one hover area of a chart. Hovering it shows a cursor, a marker on
// each line, and a panel of the values there.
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

	// panelX is the panel's left edge.
	panelX float64

	// panelY is its top.
	panelY float64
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
	// id names it within the page.
	id string

	// rows are the series in order.
	rows []legendRow

	// width is the panel's width.
	width float64

	// height is its height.
	height float64
}

// legendRow is one series in a hover panel.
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

	// cursor is where the cursor line stands.
	cursor float64
}

// hoverFrame is the plotting area the hover areas cover.
type hoverFrame struct {
	// left is where it starts.
	left float64

	// right is where it ends.
	right float64

	// top is its top.
	top float64

	// bottom is its bottom.
	bottom float64

	// width is the whole chart's width.
	width float64
}

// Layout of a hover panel in SVG units. The chart's text is 11 units of a
// monospaced font. Each character is thus about 6.6 units wide.
const (
	// charWidth is the width of one character.
	charWidth = 6.6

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

	// minHoverWidth is the narrowest a hover area gets. A chart with more
	// points than fit shows a sample of them.
	minHoverWidth = 12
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

// hovers turns columns into hover areas. The areas tile the plotting area
// with no gaps. Each panel sits right of its cursor. A panel that would pass
// the right edge sits left of it.
//
// Parameters:
//   - id: names the legend within the page.
//   - rows: the series.
//   - columns: the places from left to right.
//   - frame: the plotting area.
//
// Returns:
//   - legend: the shared part of the panels.
//   - []hover: the hover areas.
func hovers(id string, rows []legendRow, columns []hoverColumn, frame hoverFrame) (legend, []hover) {
	shared := legend{id: id, rows: rows, width: 0, height: 0}

	labelChars, valueChars, headingChars := 0, 0, 0

	for _, row := range rows {
		labelChars = max(labelChars, utf8.RuneCountInString(row.label))
	}

	for _, column := range columns {
		headingChars = max(headingChars, utf8.RuneCountInString(column.heading))

		for _, value := range column.values {
			valueChars = max(valueChars, utf8.RuneCountInString(value))
		}
	}

	shared.width = panelPad + panelPad + math.Max(
		swatchWidth+swatchGap+charWidth*float64(labelChars)+columnGap+charWidth*float64(valueChars),
		charWidth*float64(headingChars),
	)
	shared.height = rowY(len(rows)-1) + panelPad

	areas := make([]hover, 0, len(columns))

	for i, column := range columns {
		left, right := frame.left, frame.right
		if i > 0 {
			left = (columns[i-1].cursor + column.cursor) / halves
		}

		if i < len(columns)-1 {
			right = (column.cursor + columns[i+1].cursor) / halves
		}

		panelX := column.cursor + panelGap
		if panelX+shared.width > frame.right {
			panelX = math.Max(column.cursor-panelGap-shared.width, 0)
		}

		values := make([]string, 0, len(column.values))

		for _, value := range column.values {
			if value == "" {
				value = noValue
			}

			values = append(values, value)
		}

		areas = append(areas, hover{
			heading: column.heading, values: values, markers: column.markers, x: left, width: right - left,
			cursor: column.cursor, panelX: math.Min(panelX, math.Max(frame.width-shared.width, 0)),
			panelY: frame.top + swatchRaise,
		})
	}

	return shared, areas
}

// hoverAreas computes the chart's hover areas. A chart with more points than
// fit samples them evenly.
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

		rows = append(rows, legendRow{label: line.Label, color: line.Color, dashed: line.Dashed})
		drawn = append(drawn, line)

		values := make(map[time.Time]float64, len(line.Points))
		for _, point := range line.Points {
			values[point.Time] = point.Avg
			times = append(times, point.Time)
		}

		byTime = append(byTime, values)
	}

	slices.SortFunc(times, time.Time.Compare)

	times = sample(slices.Compact(times), int((geometry.right-geometry.left)/minHoverWidth))

	columns := make([]hoverColumn, 0, len(times))

	for _, at := range times {
		column := hoverColumn{
			heading: c.formatTime(at, 0), values: make([]string, len(drawn)), markers: nil,
			cursor: geometry.x(c, at.Add(c.Step/halves)),
		}

		for row, line := range drawn {
			value, ok := byTime[row][at]
			if !ok {
				continue
			}

			column.values[row] = FormatValue(value) + line.Unit
			column.markers = append(column.markers, marker{
				color: line.Color, y: geometry.y(value, geometry.axisOf(line.Unit)),
			})
		}

		columns = append(columns, column)
	}

	return hovers("chart-"+c.ID+"-legend", rows, columns, hoverFrame{
		left: geometry.left, right: geometry.right, top: geometry.top, bottom: geometry.bottom, width: geometry.width,
	})
}

// sample picks up to limit items spread evenly. It keeps the first and the
// last.
//
// Parameters:
//   - items: the items in order.
//   - limit: the most to keep.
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
