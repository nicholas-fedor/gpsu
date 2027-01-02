// Copyright (c) Nicholas Fedor 2027 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// plotLine is one series' path and its band when drawn.
type plotLine struct {
	// color is its color.
	color Color

	// path is its line as an SVG path. It breaks where readings are missing.
	path string

	// band is the area between its minimum and maximum as an SVG path, or "".
	// It breaks where the line does.
	band string

	// lone are the readings with others missing on both sides. The path and the
	// band leave them out.
	lone []loneReading

	// dashed draws it dashed.
	dashed bool
}

// loneReading is a reading no line reaches.
type loneReading struct {
	// x is its horizontal position in percent.
	x float64

	// y is its average's vertical position.
	y float64

	// top is its maximum's vertical position. Without a band it is y.
	top float64

	// bottom is its minimum's vertical position. Without a band it is y.
	bottom float64
}

// Lines and their gaps.
const (
	// loneSize is the side in pixels of the square that marks a lone reading.
	loneSize = 3

	// gapSpacing is how many times their usual spacing two points may lie
	// apart before a chart breaks between them.
	gapSpacing = 2.5
)

// plotLine computes one series' path and band. It breaks both at each gap
// between its points.
//
// Parameters:
//   - geometry: the geometry so far, with the axes.
//   - line: the series.
//
// Returns:
//   - plotLine: its path, its band, and its lone readings.
func (c *Chart) plotLine(geometry *plot, line *Line) plotLine {
	scale := geometry.axisOf(line.Unit)
	drawn := plotLine{color: line.Color, path: "", band: "", lone: nil, dashed: line.Dashed}

	if scale == nil {
		return drawn
	}

	var path, band strings.Builder

	for _, run := range runsOf(line.Points, c.Step) {
		if len(run) == 1 {
			drawn.lone = append(drawn.lone, c.loneReading(geometry, scale, run[0]))

			continue
		}

		var middle, upper, lower []string

		for _, point := range run {
			across := c.middle(point.Time)

			middle = append(middle, coordinates(across, geometry.frame.y(point.Avg, scale)))

			if c.Band {
				upper = append(upper, coordinates(across, geometry.frame.y(point.Max, scale)))
				lower = append(lower, coordinates(across, geometry.frame.y(point.Min, scale)))
			}
		}

		path.WriteString(pathThrough(middle))

		if c.Band {
			slices.Reverse(lower)
			band.WriteString(pathThrough(append(upper, lower...)) + "Z")
		}
	}

	drawn.path, drawn.band = path.String(), band.String()

	return drawn
}

// loneReading places a reading no line reaches.
//
// Parameters:
//   - geometry: the geometry so far.
//   - scale: the series' axis.
//   - point: the reading.
//
// Returns:
//   - loneReading: its place.
func (c *Chart) loneReading(geometry *plot, scale *axis, point Point) loneReading {
	y := geometry.frame.y(point.Avg, scale)
	placed := loneReading{x: c.middle(point.Time), y: y, top: y, bottom: y}

	if c.Band {
		placed.top, placed.bottom = geometry.frame.y(point.Max, scale), geometry.frame.y(point.Min, scale)
	}

	return placed
}

// middle returns where a point stands. That is the middle of the step it covers.
//
// Parameters:
//   - at: the start of the step.
//
// Returns:
//   - float64: the position in percent of the plotting area's width.
func (c *Chart) middle(at time.Time) float64 {
	return c.x(at.Add(c.Step / halves))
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

// pathThrough draws a line through places.
//
// Parameters:
//   - places: the places' coordinates in order.
//
// Returns:
//   - string: the SVG path, or "" for no places.
func pathThrough(places []string) string {
	if len(places) == 0 {
		return ""
	}

	return "M" + strings.Join(places, "L")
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

// runsOf splits points at each gap that is too long for a line to cross.
//
// Parameters:
//   - points: the points, oldest first.
//   - step: the time each point covers.
//
// Returns:
//   - [][]Point: the runs of points a line joins, oldest first.
func runsOf(points []Point, step time.Duration) [][]Point {
	gap := gapOf(points, func(point Point) time.Time { return point.Time }, step)
	runs := [][]Point{}
	first := 0

	for i := range points {
		if i+1 == len(points) || points[i+1].Time.Sub(points[i].Time) > gap {
			runs = append(runs, points[first:i+1])
			first = i + 1
		}
	}

	return runs
}
