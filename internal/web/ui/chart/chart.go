// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Chart is the data of one chart: its series over a time range.
type Chart struct {
	// From is the first time drawn.
	From time.Time

	// To is the first time not drawn.
	To time.Time

	// Location is the time zone of the time labels, or nil for UTC.
	Location *time.Location

	// ID names the chart within its page. Its hover panels refer to it.
	ID string

	// Lines are the series.
	Lines []Line

	// Limits are values marked across the chart.
	Limits []Limit

	// Spans are stretches of time shaded behind the lines.
	Spans []Span

	// Step is the time each point covers.
	Step time.Duration

	// Height is the chart's height in pixels. A chart with more names than fit
	// beside it is drawn taller.
	Height float64

	// MostHovers is how many hover areas the chart has at most, or 0 for one at
	// each point. Each one adds to the page's size.
	MostHovers int

	// Clock12 labels times on a 12-hour clock.
	Clock12 bool

	// Band draws each series' minimum and maximum around its average.
	Band bool

	// Bare draws only the lines. A sparkline uses it.
	Bare bool
}

// Line is one series of a chart.
type Line struct {
	// Label names the series in the legend.
	Label string

	// Unit is the unit of its values. An example is "°C".
	Unit string

	// Color is the color of its line.
	Color Color

	// Points are its values from oldest to newest.
	Points []Point

	// Dashed draws its line dashed. It marks a speed gpsu set rather than read.
	Dashed bool
}

// Limit is a value a chart marks with a dashed line across it. An example is a
// handoff temperature.
type Limit struct {
	// Label names it at the line's right end.
	Label string

	// Unit is its unit. A limit draws only beside a series of its unit.
	Unit string

	// Value is where it stands.
	Value float64
}

// Point is one point of a series. It holds the minimum, average, and
// maximum of its readings over a step.
type Point struct {
	// Time is the start of the step.
	Time time.Time

	// Min is the lowest reading.
	Min float64

	// Avg is the average reading.
	Avg float64

	// Max is the highest reading.
	Max float64
}

// Color is one of the series palette's colors.
type Color string

// seriesClasses are how a series color draws: the classes of its line and
// its band, and its line's width.
type seriesClasses struct {
	// stroke colors its line.
	stroke string

	// fill colors its band, its end label, and its hover marker.
	fill string

	// width is its line's stroke width in pixels.
	width float64
}

// plot is a chart's geometry ready to draw. A horizontal position in the
// plotting area is a percentage of its width. Every other measure is in
// pixels. The axes and the names stand in columns beside the plotting area.
type plot struct {
	// endsFit is the chart's width from which the names stand beside it.
	endsFit *fit

	// axes are the value axes. Each unit has one. The first sits on the left.
	axes []axis

	// lines are the series' paths.
	lines []plotLine

	// limits are the limits' names at their lines' heights.
	limits []level

	// spans are the shaded stretches of time.
	spans []plotSpan

	// times are the time labels.
	times []timeLabel

	// names name the lines and the limits in order. A chart too narrow for
	// names beside it shows them below.
	names []lineName

	// ends are the names beside the plotting area, from top to bottom.
	ends []lineName

	// hovers are the hover areas.
	hovers []hover

	// legend is the part every hover panel shares.
	legend legend

	// frame is where the plotting area stands.
	frame frame

	// endsWidth is the width of the names' column.
	endsWidth float64
}

// label is a text at a position.
type label struct {
	// text is the text.
	text string

	// x is its horizontal position.
	x float64

	// y is its vertical position.
	y float64
}

// plotLine is one series' path and its band when drawn.
type plotLine struct {
	// color is its color.
	color Color

	// path is its line as an SVG path. It breaks where readings are missing.
	path string

	// band is the polygon between its minimum and maximum, or "".
	band string

	// dashed draws it dashed.
	dashed bool
}

// Series colors.
const (
	// ColorText is the text color. The control temperature uses it.
	ColorText Color = "text"

	// ColorCPU1 is the first processor's color.
	ColorCPU1 Color = "cpu1"

	// ColorCPU2 is the second processor's color.
	ColorCPU2 Color = "cpu2"

	// ColorInlet is the inlet's color.
	ColorInlet Color = "inlet"

	// ColorExhaust is the exhaust's color.
	ColorExhaust Color = "exhaust"

	// ColorFan is the fan speed's color.
	ColorFan Color = "fan"

	// ColorPower is the power's color.
	ColorPower Color = "power"

	// ColorConnection is the color of connection health.
	ColorConnection Color = "connection"

	// ColorAccent is the accent color. A fan curve uses it.
	ColorAccent Color = "accent"

	// ColorSubtle is the subtle text color. A curve drawn beneath another
	// uses it.
	ColorSubtle Color = "subtle"

	// colorLimit is a limit's color.
	colorLimit Color = "limit"
)

// Layout of a chart in pixels.
const (
	// marginTop leaves room for the top tick label.
	marginTop = 10

	// marginBottom leaves room for the time labels.
	marginBottom = 24

	// minAxisWidth is the narrowest column of a value axis' labels.
	minAxisWidth = 44

	// labelGap is the room between the plotting area and the text beside it.
	labelGap = 8

	// labelBaseline lowers a tick label to center it on its grid line.
	labelBaseline = 4

	// minEndsWidth is the narrowest column of the lines' names.
	minEndsWidth = 96

	// leastPlot is the narrowest plotting area that leaves room for names
	// beside it.
	leastPlot = 256

	// endSpacing is the least distance between two lines' names.
	endSpacing = 12

	// endAscent is the room the top name needs above its baseline.
	endAscent = 9

	// timeBaseline is the time labels' distance from the bottom.
	timeBaseline = 6
)

// Spacing of ticks and labels.
const (
	// ticks is about how many value ticks an axis gets.
	ticks = 4

	// maxAxes is the most value axes a chart draws.
	maxAxes = 3

	// gapSpacing is how many times their usual spacing two points may lie
	// apart before a chart breaks between them.
	gapSpacing = 2.5

	// flat is the smallest range an axis spans before it is widened.
	flat = 1e-9

	// decade is the base of the tick magnitudes.
	decade = 10

	// halves splits a step to find its middle.
	halves = 2

	// wholeWidth is the plotting area's width in percent.
	wholeWidth = 100
)

// Decimals of a value by its magnitude.
const (
	// wholeFrom is the magnitude from which values show no decimals.
	wholeFrom = 100

	// tenthsFrom is the magnitude from which values show one decimal.
	tenthsFrom = 1

	// fineDecimals are the decimals of the smallest values.
	fineDecimals = 2
)

// palette maps each series color to how it draws. The classes are spelled
// out in full so Tailwind finds them. The control temperature and the fans
// draw heaviest. Power draws lightest.
var palette = map[Color]seriesClasses{
	ColorText:       {"stroke-text", "fill-text", 1.75},
	ColorCPU1:       {"stroke-series-cpu1", "fill-series-cpu1", 1.5},
	ColorCPU2:       {"stroke-series-cpu2", "fill-series-cpu2", 1.5},
	ColorInlet:      {"stroke-series-inlet", "fill-series-inlet", 1.25},
	ColorExhaust:    {"stroke-series-exhaust", "fill-series-exhaust", 1.25},
	ColorFan:        {"stroke-series-fan", "fill-series-fan", 1.75},
	ColorPower:      {"stroke-series-power", "fill-series-power", 1.25},
	ColorConnection: {"stroke-info", "fill-info", 1.25},
	ColorAccent:     {"stroke-accent", "fill-accent", 1.75},
	ColorSubtle:     {"stroke-text-subtle", "fill-text-subtle", 1.25},
	colorLimit:      {"stroke-critical", "fill-critical", 1},
}

// fullHeight returns the height a chart is drawn at. It leaves room for the
// name of every line and limit, from the top name down to the one at the plot's
// bottom. A sparkline has no names.
//
// Returns:
//   - float64: the chart's own height, or more when its names need it.
func (c *Chart) fullHeight() float64 {
	if c.Bare {
		return c.Height
	}

	between := endSpacing * float64(len(c.Lines)+len(c.Limits)-1)

	return max(c.Height, endAscent+between+marginBottom-labelBaseline)
}

// layout computes a chart's geometry.
//
// Returns:
//   - plot: the geometry. A sparkline's has only axes and lines.
func (c *Chart) layout() plot {
	units := c.units()
	height := c.fullHeight()
	geometry := plot{
		axes: make([]axis, 0, len(units)), lines: make([]plotLine, 0, len(c.Lines)), limits: nil,
		spans: nil, times: nil, names: nil, ends: nil, endsFit: nil, hovers: nil,
		legend: legend{id: "", rows: nil, fit: nil, width: 0, height: 0},
		frame:  frame{top: marginTop, bottom: height - marginBottom, height: height}, endsWidth: minEndsWidth,
	}

	if c.Bare {
		geometry.frame.top, geometry.frame.bottom = 1, height-1
	}

	for i, unit := range units {
		anchor := anchorStart
		if i == 0 {
			anchor = anchorEnd
		}

		bottom, top, step := c.scale(unit)

		geometry.axes = append(geometry.axes, geometry.frame.newAxis(unit, anchor, bottom, top, step))
	}

	for i := range c.Lines {
		geometry.lines = append(geometry.lines, c.plotLine(&geometry, &c.Lines[i]))
	}

	if c.Bare {
		return geometry
	}

	geometry.limits = c.plotLimits(&geometry)
	geometry.spans = c.plotSpans()
	geometry.times = c.timeLabels(height - timeBaseline)
	geometry.names = c.names(&geometry)
	geometry.ends = spread(geometry.names, geometry.frame.bottom+labelBaseline)

	for _, name := range geometry.names {
		geometry.endsWidth = max(geometry.endsWidth, labelGap+textWidth(name.label))
	}

	before, after := geometry.sides()

	geometry.endsFit = fitOf(before + leastPlot + after - edgeRoom + geometry.endsWidth)
	geometry.legend, geometry.hovers = c.hoverAreas(&geometry)

	return geometry
}

// plotLimits places the limits' lines.
//
// Parameters:
//   - geometry: the geometry so far, with the axes.
//
// Returns:
//   - []level: each limit's name at its line's height. A limit without an axis
//     is left out.
func (c *Chart) plotLimits(geometry *plot) []level {
	placed := make([]level, 0, len(c.Limits))

	for _, limit := range c.Limits {
		if scale := geometry.axisOf(limit.Unit); scale != nil {
			placed = append(placed, level{text: limit.Label, y: geometry.frame.y(limit.Value, scale)})
		}
	}

	return placed
}

// plotLine computes one series' path. It breaks the path where readings are
// missing.
//
// Parameters:
//   - geometry: the geometry so far, with the axes.
//   - line: the series.
//
// Returns:
//   - plotLine: its path.
func (c *Chart) plotLine(geometry *plot, line *Line) plotLine {
	scale := geometry.axisOf(line.Unit)
	drawn := plotLine{color: line.Color, path: "", band: "", dashed: line.Dashed}

	if scale == nil {
		return drawn
	}

	var (
		path         strings.Builder
		upper, lower []string
		last         time.Time
	)

	gap := gapOf(line.Points, func(point Point) time.Time { return point.Time }, c.Step)

	for i, point := range line.Points {
		across := c.x(point.Time.Add(c.Step / halves))

		if i == 0 || point.Time.Sub(last) > gap {
			path.WriteString("M")
		} else {
			path.WriteString("L")
		}

		last = point.Time
		path.WriteString(coordinates(across, geometry.frame.y(point.Avg, scale)))

		if c.Band {
			upper = append(upper, coordinates(across, geometry.frame.y(point.Max, scale)))
			lower = append(lower, coordinates(across, geometry.frame.y(point.Min, scale)))
		}
	}

	drawn.path = path.String()

	if c.Band && len(upper) > 0 {
		slices.Reverse(lower)

		drawn.band = strings.Join(append(upper, lower...), " ")
	}

	return drawn
}

// x returns the horizontal position of a time.
//
// Parameters:
//   - at: the time.
//
// Returns:
//   - float64: the position in percent of the plotting area's width. It is 0 on
//     a chart without a range.
func (c *Chart) x(at time.Time) float64 {
	span := c.To.Sub(c.From)
	if span <= 0 {
		return 0
	}

	return wholeWidth * float64(at.Sub(c.From)) / float64(span)
}

// classesOf returns a series color's classes. An unknown color gets the text
// color's.
//
// Parameters:
//   - color: the color.
//
// Returns:
//   - seriesClasses: its classes.
func classesOf(color Color) seriesClasses {
	if classes, ok := palette[color]; ok {
		return classes
	}

	return palette[ColorText]
}

// coordinates formats a point for an SVG path.
//
// Parameters:
//   - across: its horizontal position in percent.
//   - down: its vertical position in pixels.
//
// Returns:
//   - string: "x,y". The percentage has two decimals, which place it within a
//     tenth of a pixel.
func coordinates(across, down float64) string {
	return fmt.Sprintf("%.2f,%.1f", across, down)
}

// FormatValue formats a value with no more decimals than it needs. A value
// from 100 has none. A value from 1 has one. A smaller value has two.
//
// Parameters:
//   - value: the value.
//
// Returns:
//   - string: the text.
func FormatValue(value float64) string {
	decimals := fineDecimals

	if magnitude := math.Abs(value); magnitude >= wholeFrom {
		decimals = 0
	} else if magnitude >= tenthsFrom {
		decimals = 1
	}

	text := strconv.FormatFloat(value, 'f', decimals, 64)
	if strings.Contains(text, ".") {
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}

	if text == "-0" {
		return "0"
	}

	return text
}

// gapOf returns the longest time two neighboring points may lie apart before a
// chart breaks between them. It allows for points that usually lie further
// apart than a step, as those of a long reading interval do.
//
// Parameters:
//   - points: the points, oldest first.
//   - timeOf: returns a point's time.
//   - step: the time each point covers.
//
// Returns:
//   - [time.Duration]: the time. It is two and a half times the step or the
//     points' usual spacing, whichever is longer.
func gapOf[T any](points []T, timeOf func(T) time.Time, step time.Duration) time.Duration {
	apart := make([]time.Duration, 0, len(points))
	for i := 1; i < len(points); i++ {
		apart = append(apart, timeOf(points[i]).Sub(timeOf(points[i-1])))
	}

	usual := step

	if len(apart) > 0 {
		slices.Sort(apart)

		usual = max(step, apart[len(apart)/halves])
	}

	return time.Duration(gapSpacing * float64(usual))
}
