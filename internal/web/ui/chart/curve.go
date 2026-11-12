// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"math"
	"slices"
	"strings"
)

// Curve is a fan curve. It holds the fan speed for each control temperature.
// It also holds the hand-off temperature and the current operating point.
type Curve struct {
	// Now is the current operating point, or nil.
	Now *CurvePoint

	// Unit is the temperatures' unit. An example is "°C".
	Unit string

	// ID names the chart within its page. Hovering it shows each curve's
	// speed when it is set.
	ID string

	// Label names the curve in the hover panel.
	Label string

	// ConfiguredLabel names the curve drawn beneath in the hover panel.
	ConfiguredLabel string

	// Points are the curve's points sorted by temperature.
	Points []CurvePoint

	// Configured is the configured curve. It is drawn beneath when another
	// runs. It is nil when the configured curve runs.
	Configured []CurvePoint

	// Handoff is the control temperature's limit, or 0 for none. Past it the
	// fans run at their maximum.
	Handoff float64

	// MinPercent is the slowest the fans may run.
	MinPercent float64

	// Width is the chart's width in SVG units.
	Width float64

	// Height is the chart's height in SVG units.
	Height float64
}

// CurvePoint is one point of a fan curve.
type CurvePoint struct {
	// Temp is the control temperature.
	Temp float64

	// Percent is the fan speed.
	Percent float64
}

// curvePlot is a fan curve's geometry ready to draw.
type curvePlot struct {
	// now is the current operating point, or nil.
	now *label

	// path is the curve's line.
	path string

	// configured is the configured curve's line, or "".
	configured string

	// temps are the temperature labels.
	temps []label

	// percents are the speed labels.
	percents []label

	// grid are the y positions of the speed grid lines.
	grid []float64

	// dots are the curve's points.
	dots []label

	// hovers are the hover areas.
	hovers []hover

	// legend is the part every hover panel shares.
	legend legend

	// floor is the top of the band below the slowest speed.
	floor float64

	// handoff is where the limit's line stands, or 0 for none.
	handoff float64

	// left is where the plotting area starts.
	left float64

	// right is where it ends.
	right float64

	// top is its top.
	top float64

	// bottom is its bottom.
	bottom float64

	// width is the chart's width.
	width float64

	// height is the chart's height.
	height float64
}

// Spacing of a curve's labels.
const (
	// percentTicks is how many speed ticks a curve gets.
	percentTicks = 4

	// tempPadding widens the temperature axis past the curve's ends.
	tempPadding = 5

	// fullSpeed is the fastest the fans run.
	fullSpeed = 100

	// nowGap is how far the operating point's label stands from its line.
	nowGap = 6

	// pointSize is the side of the square that marks each of the curve's
	// points and the operating point.
	pointSize = 6
)

// extent returns the lowest and highest temperatures a curve shows. The
// range covers the points and the hand-off. It also covers the operating
// point.
//
// Returns:
//   - low: the lowest temperature.
//   - high: the highest temperature.
//
//nolint:nonamedreturns // Same-type returns need names.
func (c *Curve) extent() (low, high float64) {
	low, high = math.Inf(1), math.Inf(-1)

	temps := make([]float64, 0, len(c.Points)+len(c.Configured)+halves)
	for _, point := range append(slices.Clone(c.Points), c.Configured...) {
		temps = append(temps, point.Temp)
	}

	if c.Handoff > 0 {
		temps = append(temps, c.Handoff)
	}

	if c.Now != nil {
		temps = append(temps, c.Now.Temp)
	}

	for _, temp := range temps {
		low, high = math.Min(low, temp), math.Max(high, temp)
	}

	if math.IsInf(low, 1) {
		return 0, fullSpeed
	}

	return low, high
}

// hoverAreas computes a curve's hover areas. Each whole degree on the axis
// has one. A chart with more degrees than fit samples them evenly.
//
// Parameters:
//   - geometry: the geometry so far.
//   - bottom: the lowest temperature on the axis.
//   - top: the highest.
//   - across: maps a temperature to its x position.
//   - down: maps a speed to its y position.
//
// Returns:
//   - legend: the shared part of the panels.
//   - []hover: the hover areas.
func (c *Curve) hoverAreas(
	geometry *curvePlot, bottom, top float64, across, down func(float64) float64,
) (legend, []hover) {
	curves := []struct {
		points []CurvePoint
		row    legendRow
	}{
		{points: c.Points, row: legendRow{label: c.Label, color: ColorAccent, dashed: false}},
		{points: c.Configured, row: legendRow{label: c.ConfiguredLabel, color: ColorSubtle, dashed: true}},
	}

	rows := make([]legendRow, 0, len(curves))

	for _, drawn := range curves {
		if len(drawn.points) > 0 {
			rows = append(rows, drawn.row)
		}
	}

	temps := make([]float64, 0, int(top-bottom)+1)
	for temp := math.Ceil(bottom); temp <= top; temp++ {
		temps = append(temps, temp)
	}

	temps = sample(temps, int((geometry.right-geometry.left)/minHoverWidth))

	columns := make([]hoverColumn, 0, len(temps))

	for _, temp := range temps {
		column := hoverColumn{
			heading: FormatValue(temp) + "\u00a0" + c.Unit, values: nil, markers: nil, cursor: across(temp),
		}

		for _, drawn := range curves {
			if len(drawn.points) == 0 {
				continue
			}

			speed := speedAt(drawn.points, temp)

			column.values = append(column.values, FormatValue(speed)+"%")
			column.markers = append(column.markers, marker{color: drawn.row.color, y: down(speed)})
		}

		columns = append(columns, column)
	}

	return hovers("curve-"+c.ID+"-legend", rows, columns, hoverFrame{
		left: geometry.left, right: geometry.right, top: geometry.top, bottom: geometry.bottom, width: geometry.width,
	})
}

// layout computes a fan curve's geometry.
//
// Returns:
//   - curvePlot: the geometry.
func (c *Curve) layout() curvePlot {
	geometry := curvePlot{
		path: "", configured: "", temps: nil, percents: nil, grid: nil, dots: nil, floor: 0, handoff: 0, now: nil,
		left: marginAxis, right: c.Width - marginEdge, top: marginTop, bottom: c.Height - marginBottom,
		width: c.Width, height: c.Height, hovers: nil, legend: legend{id: "", rows: nil, width: 0, height: 0},
	}

	low, high := c.extent()
	bottom, top, step := niceScale(low-tempPadding, high+tempPadding)
	across := func(temp float64) float64 {
		return geometry.left + (geometry.right-geometry.left)*(temp-bottom)/(top-bottom)
	}
	down := func(percent float64) float64 {
		return geometry.bottom - (geometry.bottom-geometry.top)*percent/fullSpeed
	}

	for temp := bottom; temp <= top+step/halves; temp += step {
		geometry.temps = append(geometry.temps,
			label{text: FormatValue(temp) + "°", x: across(temp), y: c.Height - timeBaseline})
	}

	for i := range percentTicks + 1 {
		percent := float64(fullSpeed * i / percentTicks)

		geometry.grid = append(geometry.grid, down(percent))
		geometry.percents = append(geometry.percents,
			label{text: FormatValue(percent) + "%", x: geometry.left - labelGap, y: down(percent) + labelBaseline})
	}

	for _, point := range c.Points {
		geometry.dots = append(geometry.dots, label{text: "", x: across(point.Temp), y: down(point.Percent)})
	}

	geometry.path = linePath(c.Points, across, down)
	geometry.configured = linePath(c.Configured, across, down)
	geometry.floor = down(c.MinPercent)

	if c.Handoff > 0 {
		geometry.handoff = across(c.Handoff)
	}

	if c.ID != "" {
		geometry.legend, geometry.hovers = c.hoverAreas(&geometry, bottom, top, across, down)
	}

	if c.Now != nil {
		text := FormatValue(c.Now.Temp) + "\u00a0" + c.Unit + " → " + FormatValue(c.Now.Percent) + "%"

		geometry.now = &label{text: "now " + text, x: across(c.Now.Temp), y: down(c.Now.Percent)}
	}

	return geometry
}

// nowAnchor says which way the operating point's label runs from its line.
// It runs right in the plot's left half and left in its right half. It
// therefore never crosses the line or leaves the chart.
//
// Returns:
//   - string: "start" or "end", for text-anchor.
func (p *curvePlot) nowAnchor() string {
	if p.now != nil && p.now.x > (p.left+p.right)/2 {
		return "end"
	}

	return "start"
}

// nowTextX returns where the operating point's label stands.
//
// Returns:
//   - float64: a little right of the line, or left of it in the plot's
//     right half.
func (p *curvePlot) nowTextX() float64 {
	if p.now == nil {
		return 0
	}

	if p.nowAnchor() == "end" {
		return p.now.x - nowGap
	}

	return p.now.x + nowGap
}

// linePath draws a line through a curve's points.
//
// Parameters:
//   - points: the points, by temperature.
//   - across: maps a temperature to its x position.
//   - down: maps a speed to its y position.
//
// Returns:
//   - string: the SVG path, or "" for no points.
func linePath(points []CurvePoint, across, down func(float64) float64) string {
	var path strings.Builder

	for i, point := range points {
		if i == 0 {
			path.WriteString("M")
		} else {
			path.WriteString("L")
		}

		path.WriteString(coordinates(across(point.Temp), down(point.Percent)))
	}

	return path.String()
}

// speedAt returns a curve's fan speed at a temperature. It interpolates
// between points as the controller does. Beyond the ends it holds the first
// or last point's speed.
//
// Parameters:
//   - points: the curve's points by temperature. There is at least one.
//   - temp: the temperature.
//
// Returns:
//   - float64: the speed in percent.
func speedAt(points []CurvePoint, temp float64) float64 {
	if temp <= points[0].Temp {
		return points[0].Percent
	}

	for i := 1; i < len(points); i++ {
		if temp <= points[i].Temp {
			low, high := points[i-1], points[i]

			return low.Percent + (temp-low.Temp)/(high.Temp-low.Temp)*(high.Percent-low.Percent)
		}
	}

	return points[len(points)-1].Percent
}
