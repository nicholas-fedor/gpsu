// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"cmp"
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

	// Spans are stretches of time shaded behind the lines.
	Spans []Span

	// Step is the time each point covers.
	Step time.Duration

	// Width is the chart's width in SVG units.
	Width float64

	// Height is the chart's height in SVG units.
	Height float64

	// Clock12 labels times on a 12-hour clock.
	Clock12 bool

	// Band draws each series' minimum and maximum around its average.
	Band bool

	// Bare draws only the lines. A sparkline uses it.
	Bare bool
}

// Span is a stretch of time a chart shades behind its lines.
type Span struct {
	// From is when it starts.
	From time.Time

	// To is when it ends.
	To time.Time

	// Shade is what it marks.
	Shade Shade
}

// Shade is what a span marks.
type Shade string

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

// slope is which way a span's hatching leans.
type slope int

// shadeStyle is how a span's shade draws and what its legend says.
type shadeStyle struct {
	// label names it in the legend.
	label string

	// stroke colors its hatching.
	stroke string

	// opacity is its hatching's opacity.
	opacity string

	// swatch styles its legend swatch.
	swatch string

	// hatch is which way its hatching leans.
	hatch slope

	// edged draws its edges dashed. A span that changed nothing has them.
	edged bool
}

// plotSpan is a span's place in the plotting area.
type plotSpan struct {
	// shade is what it marks.
	shade Shade

	// hatch is its hatching as an SVG path, or "".
	hatch string

	// left is where it starts.
	left float64

	// width is how wide it is.
	width float64
}

// seriesClasses are how a series color draws: the classes of its line and
// its band, and its line's width.
type seriesClasses struct {
	// stroke colors its line.
	stroke string

	// fill colors its band, its end label, and its hover marker.
	fill string

	// width is its line's stroke width in SVG units.
	width float64
}

// plot is a chart's geometry ready to draw.
type plot struct {
	// axes are the value axes. Each unit has one. The first sits on the left.
	axes []axis

	// lines are the series' paths.
	lines []plotLine

	// spans are the shaded stretches of time.
	spans []plotSpan

	// times are the time labels.
	times []label

	// ends name each line at its right end.
	ends []endLabel

	// hovers are the hover areas.
	hovers []hover

	// grid are the y positions of the horizontal grid lines.
	grid []float64

	// legend is the part every hover panel shares.
	legend legend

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

// axis is one value axis.
type axis struct {
	// unit is its unit.
	unit string

	// labels are its tick labels.
	labels []label

	// x is where its labels stand.
	x float64

	// min is the value at the bottom.
	min float64

	// max is the value at the top.
	max float64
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

// endLabel names a line beside its last point.
type endLabel struct {
	// color is its line's color.
	color Color

	// label is its text and position.
	label label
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
)

// Leans of a span's hatching.
const (
	// noHatch draws no hatching.
	noHatch slope = 0

	// leanRight runs from bottom left to top right.
	leanRight slope = 1

	// leanLeft runs from top left to bottom right.
	leanLeft slope = -1
)

// Shades of a span.
const (
	// ShadeRamped marks load anticipation ramped the fans ahead of.
	ShadeRamped Shade = "ramped"

	// ShadeExpected marks load anticipation expected but didn't ramp for.
	ShadeExpected Shade = "expected"

	// ShadeIDRAC marks time the iDRAC ran the fans.
	ShadeIDRAC Shade = "idrac"
)

// Layout of a chart in SVG units.
const (
	// marginTop leaves room for the top tick label.
	marginTop = 10

	// marginBottom leaves room for the time labels.
	marginBottom = 24

	// marginAxis is the width of each value axis' labels.
	marginAxis = 44

	// marginEdge is the room on a side without an axis.
	marginEdge = 12

	// labelGap is the room between an axis' labels and the plotting area.
	labelGap = 8

	// labelBaseline lowers a tick label to center it on its grid line.
	labelBaseline = 4

	// marginEnds is the room right of the plot and its axes for each line's
	// name.
	marginEnds = 96

	// endSpacing is the least distance between two lines' names.
	endSpacing = 12

	// hatchSpacing is the horizontal distance between hatch lines. It sets
	// them 7 units apart across their 45 degree lean.
	hatchSpacing = 7 * math.Sqrt2

	// timeBaseline is the time labels' distance from the bottom.
	timeBaseline = 6
)

// Spacing of ticks and labels.
const (
	// ticks is about how many value ticks an axis gets.
	ticks = 4

	// timeLabels is about how many time labels a chart gets.
	timeLabels = 6

	// maxAxes is the most value axes a chart draws.
	maxAxes = 3

	// gapSpacing is how many times its usual spacing two points of a line may
	// lie apart before the line breaks between them.
	gapSpacing = 2.5

	// flat is the smallest range an axis spans before it is widened.
	flat = 1e-9

	// decade is the base of the tick magnitudes.
	decade = 10

	// halves splits a step to find its middle.
	halves = 2
)

// percentUnit is the unit of a percentage. Its axis always spans 0 to 100%
// so a fan speed reads in proportion to full speed.
const percentUnit = "%"

// Decimals of a value by its magnitude.
const (
	// wholeFrom is the magnitude from which values show no decimals.
	wholeFrom = 100

	// tenthsFrom is the magnitude from which values show one decimal.
	tenthsFrom = 1

	// fineDecimals are the decimals of the smallest values.
	fineDecimals = 2
)

// Ranges that change how times are labeled.
const (
	// day is the longest range labeled by clock time alone.
	day = 24 * time.Hour

	// week is the longest range labeled by weekday and clock time.
	week = 8 * day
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
}

// shades are the kinds of span in the order a legend lists them.
var shades = []Shade{ShadeRamped, ShadeExpected, ShadeIDRAC}

// shadeStyles map each shade to how it draws. They are spelled out in full
// so Tailwind finds them. A ramp is hatched in the fan color leaning right.
// The iDRAC's time is hatched in the warning color leaning left. The two
// thus differ without color. An expected load that wasn't ramped for has only
// its dashed edges.
var shadeStyles = map[Shade]shadeStyle{
	ShadeRamped: {
		label: "Ramped ahead of load", stroke: "stroke-series-fan", opacity: "0.55", swatch: "hatch-ramp",
		hatch: leanRight, edged: false,
	},
	ShadeExpected: {
		label: "Expected load, not ramped", stroke: "", opacity: "", hatch: noHatch,
		swatch: "outline outline-1 -outline-offset-1 outline-dashed outline-text-subtle", edged: true,
	},
	ShadeIDRAC: {
		label: "iDRAC auto", stroke: "stroke-warn", opacity: "0.5", swatch: "hatch-idrac", hatch: leanLeft,
		edged: false,
	},
}

// Shades returns the kinds of span a chart shows, in the order its legend
// lists them.
//
// Returns:
//   - []Shade: the shades.
func (c *Chart) Shades() []Shade {
	shown := []Shade{}

	for _, shade := range shades {
		if slices.ContainsFunc(c.Spans, func(span Span) bool { return span.Shade == shade }) {
			shown = append(shown, shade)
		}
	}

	return shown
}

// endLabels names each drawn line beside its last point. Names closer than
// 12 units move apart, downward first. Any that would fall below the plot
// move back up.
//
// Parameters:
//   - geometry: the geometry so far, with the lines.
//   - axes: how many value axes the chart has.
//
// Returns:
//   - []endLabel: the names from top to bottom.
func (c *Chart) endLabels(geometry *plot, axes int) []endLabel {
	ends := make([]endLabel, 0, len(c.Lines))
	across := geometry.right + marginAxis*float64(max(axes-1, 0)) + labelGap

	for i := range c.Lines {
		line := &c.Lines[i]

		scale := geometry.axisOf(line.Unit)
		if scale == nil || len(line.Points) == 0 || geometry.lines[i].path == "" {
			continue
		}

		y := geometry.y(line.Points[len(line.Points)-1].Avg, scale) + labelBaseline

		ends = append(ends, endLabel{color: line.Color, label: label{text: line.Label, x: across, y: y}})
	}

	slices.SortStableFunc(ends, func(a, b endLabel) int { return cmp.Compare(a.label.y, b.label.y) })

	for i := 1; i < len(ends); i++ {
		ends[i].label.y = max(ends[i].label.y, ends[i-1].label.y+endSpacing)
	}

	lowest := geometry.bottom + labelBaseline
	for i := len(ends) - 1; i >= 0 && ends[i].label.y > lowest; i-- {
		ends[i].label.y = lowest

		lowest -= endSpacing
	}

	return ends
}

// extent returns the lowest and highest values of a unit's series. It counts
// the band when it is drawn.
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

	if math.IsInf(low, 1) {
		return 0, 1
	}

	return low, high
}

// formatTime formats a time label for a range. A range up to a day shows
// the clock time. A range up to a week adds the weekday. A longer range
// shows the date. A zero range formats a tooltip's full time.
//
// Parameters:
//   - at: the time.
//   - span: the chart's range.
//
// Returns:
//   - string: the label.
func (c *Chart) formatTime(at time.Time, span time.Duration) string {
	location := c.Location
	if location == nil {
		location = time.UTC
	}

	clock := "15:04"
	if c.Clock12 {
		clock = "3:04 PM"
	}

	at = at.In(location)

	switch {
	case span == 0:
		return at.Format("Mon 2006-01-02 " + clock)
	case span <= day:
		return at.Format(clock)
	case span <= week:
		return at.Format("Mon " + clock)
	default:
		return at.Format("01-02")
	}
}

// layout computes a chart's geometry.
//
// Returns:
//   - plot: the geometry.
func (c *Chart) layout() plot {
	units := c.units()
	geometry := plot{
		axes: make([]axis, 0, len(units)), lines: make([]plotLine, 0, len(c.Lines)), spans: nil, times: nil,
		hovers: nil,
		grid:   nil, left: marginAxis, right: c.Width - marginEdge, top: marginTop, bottom: c.Height - marginBottom,
		width: c.Width, height: c.Height, legend: legend{id: "", rows: nil, width: 0, height: 0}, ends: nil,
	}

	if c.Bare {
		geometry.left, geometry.right, geometry.top, geometry.bottom = 1, c.Width-1, 1, c.Height-1
	} else {
		geometry.right = c.Width - marginEnds - marginAxis*float64(max(len(units)-1, 0))
	}

	for i, unit := range units {
		bottom, top, step := c.scale(unit)

		scale := axis{unit: unit, labels: nil, x: geometry.left - labelGap, min: bottom, max: top}
		if i > 0 {
			scale.x = geometry.right + labelGap + marginAxis*float64(i-1)
		}

		for value := bottom; value <= top+step/halves; value += step {
			at := geometry.y(value, &scale)

			tick := label{text: FormatValue(value) + unit, x: scale.x, y: at + labelBaseline}

			scale.labels = append(scale.labels, tick)

			if i == 0 {
				geometry.grid = append(geometry.grid, at)
			}
		}

		if c.Bare {
			scale.labels, geometry.grid = nil, nil
		}

		geometry.axes = append(geometry.axes, scale)
	}

	for i := range c.Lines {
		geometry.lines = append(geometry.lines, c.plotLine(&geometry, &c.Lines[i]))
	}

	if !c.Bare {
		geometry.spans = c.plotSpans(&geometry)
		geometry.times = c.timeLabels(&geometry)
		geometry.ends = c.endLabels(&geometry, len(units))
		geometry.legend, geometry.hovers = c.hoverAreas(&geometry)
	}

	return geometry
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

	gap := time.Duration(gapSpacing * float64(max(c.Step, spacing(line.Points))))

	for i, point := range line.Points {
		across := geometry.x(c, point.Time.Add(c.Step/halves))

		if i == 0 || point.Time.Sub(last) > gap {
			path.WriteString("M")
		} else {
			path.WriteString("L")
		}

		last = point.Time
		path.WriteString(coordinates(across, geometry.y(point.Avg, scale)))

		if c.Band {
			upper = append(upper, coordinates(across, geometry.y(point.Max, scale)))
			lower = append(lower, coordinates(across, geometry.y(point.Min, scale)))
		}
	}

	drawn.path = path.String()

	if c.Band && len(upper) > 0 {
		slices.Reverse(lower)

		drawn.band = strings.Join(append(upper, lower...), " ")
	}

	return drawn
}

// plotSpans places the spans in the plotting area. A span outside the
// chart's time is left out. One that crosses an edge is cut there.
//
// Parameters:
//   - geometry: the geometry so far.
//
// Returns:
//   - []plotSpan: the placed spans.
func (c *Chart) plotSpans(geometry *plot) []plotSpan {
	placed := make([]plotSpan, 0, len(c.Spans))

	for _, span := range c.Spans {
		left := max(geometry.x(c, span.From), geometry.left)
		right := min(geometry.x(c, span.To), geometry.right)

		if right > left {
			placed = append(placed, plotSpan{
				shade: span.Shade, left: left, width: right - left,
				hatch: hatching(left, right, geometry.top, geometry.bottom, shadeStyles[span.Shade].hatch),
			})
		}
	}

	return placed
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

// timeLabels spaces about timeLabels labels evenly across the range. It
// formats each one for the range's length.
//
// Parameters:
//   - geometry: the geometry so far.
//
// Returns:
//   - []label: the labels.
func (c *Chart) timeLabels(geometry *plot) []label {
	span := c.To.Sub(c.From)
	if span <= 0 {
		return nil
	}

	labels := make([]label, 0, timeLabels+1)

	for i := range timeLabels + 1 {
		at := c.From.Add(span * time.Duration(i) / timeLabels)

		labels = append(labels, label{text: c.formatTime(at, span), x: geometry.x(c, at), y: c.Height - timeBaseline})
	}

	return labels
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

// x returns the horizontal position of a time.
//
// Parameters:
//   - chart: the chart.
//   - at: the time.
//
// Returns:
//   - float64: the position.
func (p *plot) x(chart *Chart, at time.Time) float64 {
	span := chart.To.Sub(chart.From)
	if span <= 0 {
		return p.left
	}

	return p.left + (p.right-p.left)*float64(at.Sub(chart.From))/float64(span)
}

// y returns the vertical position of a value on an axis.
//
// Parameters:
//   - value: the value.
//   - scale: the axis.
//
// Returns:
//   - float64: the position.
func (p *plot) y(value float64, scale *axis) float64 {
	return p.bottom - (p.bottom-p.top)*(value-scale.min)/(scale.max-scale.min)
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

// hatching returns the hatch lines of a span as an SVG path. They lean at
// 45 degrees and stand 7 units apart across their lean. They are cut at the
// span's edges.
//
// Parameters:
//   - left: the span's left edge.
//   - right: its right edge.
//   - top: the plot's top.
//   - bottom: the plot's bottom.
//   - lean: which way the lines lean.
//
// Returns:
//   - string: the path, or "" for a span without hatching.
func hatching(left, right, top, bottom float64, lean slope) string {
	if lean == noHatch {
		return ""
	}

	var path strings.Builder

	height := bottom - top

	for offset := 0.0; offset < right-left+height; offset += hatchSpacing {
		from, to := max(0, offset-height), min(right-left, offset)
		if to <= from {
			continue
		}

		// SVG's y grows downward. A line leaning right starts low on its left.
		rise := func(along float64) float64 { return top + (offset - along) }
		if lean == leanLeft {
			rise = func(along float64) float64 { return bottom - (offset - along) }
		}

		path.WriteString("M" + coordinates(left+from, rise(from)) + "L" + coordinates(left+to, rise(to)))
	}

	return path.String()
}

// coordinates formats a point for an SVG path.
//
// Parameters:
//   - across: its horizontal position.
//   - down: its vertical position.
//
// Returns:
//   - string: "x,y" to one decimal.
func coordinates(across, down float64) string {
	return fmt.Sprintf("%.1f,%.1f", across, down)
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

// spacing returns the usual time between a line's points: the median of
// the times between neighbors.
//
// Parameters:
//   - points: the points, oldest first.
//
// Returns:
//   - [time.Duration]: the spacing, or 0 for fewer than two points.
func spacing(points []Point) time.Duration {
	if len(points) < halves {
		return 0
	}

	gaps := make([]time.Duration, 0, len(points)-1)
	for i := 1; i < len(points); i++ {
		gaps = append(gaps, points[i].Time.Sub(points[i-1].Time))
	}

	slices.Sort(gaps)

	return gaps[len(gaps)/halves]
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
