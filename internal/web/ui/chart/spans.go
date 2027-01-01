// Copyright (c) Nicholas Fedor 2027 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"math"
	"slices"
	"strings"
	"time"
)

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

// Mark is one point of what a chart shades. It says how the time from then on
// is shaded.
type Mark struct {
	// Time is the start of the point.
	Time time.Time

	// Shade is what it marks, or "" for time that isn't shaded.
	Shade Shade
}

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

// hatchSpacing is the horizontal distance between hatch lines. It sets them 7
// units apart across their 45 degree lean.
const hatchSpacing = 7 * math.Sqrt2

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

// SpansOf joins marks into the spans a chart shades. A mark lasts until the next
// one. It lasts one step where marks are missing, as a line breaks there.
//
// Parameters:
//   - marks: the marks, oldest first.
//   - step: the time each one covers.
//
// Returns:
//   - []Span: the spans, oldest first.
func SpansOf(marks []Mark, step time.Duration) []Span {
	gap := gapOf(marks, func(mark Mark) time.Time { return mark.Time }, step)
	spans := []Span{}

	for i, mark := range marks {
		if mark.Shade == "" {
			continue
		}

		end := mark.Time.Add(step)
		if i+1 < len(marks) && marks[i+1].Time.Sub(mark.Time) <= gap {
			end = marks[i+1].Time
		}

		if last := len(spans) - 1; last >= 0 && spans[last].Shade == mark.Shade && spans[last].To.Equal(mark.Time) {
			spans[last].To = end

			continue
		}

		spans = append(spans, Span{From: mark.Time, To: end, Shade: mark.Shade})
	}

	return spans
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
