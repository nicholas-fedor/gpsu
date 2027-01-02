// Copyright (c) Nicholas Fedor 2027 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"slices"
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

	// hatch is one tile of its hatching as an SVG path, or "" for none.
	hatch string

	// edged draws its edges dashed. A span that changed nothing has them.
	edged bool
}

// plotSpan is a span's place in the plotting area, in percent of its width.
type plotSpan struct {
	// shade is what it marks.
	shade Shade

	// left is where it starts.
	left float64

	// width is how wide it is.
	width float64
}

// Hatching of a span. A tile is 10 pixels square, so its lines lean at 45
// degrees and stand 7 pixels apart. Each tile also draws the corners of its
// neighbors' lines. The lines then join without a notch.
const (
	// hatchTile is the side of a tile in pixels.
	hatchTile = 10

	// leanRight runs from bottom left to top right.
	leanRight = "M-1,1L1,-1M0,10L10,0M9,11L11,9"

	// leanLeft runs from top left to bottom right.
	leanLeft = "M-1,9L1,11M0,0L10,10M9,-1L11,1"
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
		label: "Expected load, not ramped", stroke: "", opacity: "", hatch: "",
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

// hatchID returns the ID of a shade's hatching within the page.
//
// Parameters:
//   - shade: the shade.
//
// Returns:
//   - string: the ID.
func (c *Chart) hatchID(shade Shade) string {
	return "chart-" + c.ID + "-hatch-" + string(shade)
}

// plotSpans places the spans in the plotting area. A span outside the
// chart's time is left out. One that crosses an edge is cut there.
//
// Returns:
//   - []plotSpan: the placed spans.
func (c *Chart) plotSpans() []plotSpan {
	placed := make([]plotSpan, 0, len(c.Spans))

	for _, span := range c.Spans {
		left, right := max(c.x(span.From), 0), min(c.x(span.To), wholeWidth)
		if right > left {
			placed = append(placed, plotSpan{shade: span.Shade, left: left, width: right - left})
		}
	}

	return placed
}
