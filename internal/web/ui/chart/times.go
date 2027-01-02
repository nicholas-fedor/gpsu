// Copyright (c) Nicholas Fedor 2027 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import "time"

// timeLabel is a label on the time axis.
type timeLabel struct {
	// class shows it only where it fits, or is "".
	class string

	// anchor is the end of it that stands at its position.
	anchor string

	// label is its text and position.
	label label
}

// Spacing of time labels.
const (
	// timeSteps is how many steps the time labels divide a chart into.
	timeSteps = 6

	// timeGap is the least room between two time labels in pixels.
	timeGap = 8
)

// Ranges that change how times are labeled.
const (
	// day is the longest range labeled by clock time alone.
	day = 24 * time.Hour

	// week is the longest range labeled by weekday and clock time.
	week = 8 * day
)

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

// timeLabels spaces seven labels evenly across the range. It formats each one
// for the range's length. A plot too narrow for all of them shows the first, the
// middle, and the last. A narrower one leaves out the middle, and then the last.
//
// Parameters:
//   - down: the labels' vertical position.
//
// Returns:
//   - []timeLabel: the labels, or nil for an empty range.
func (c *Chart) timeLabels(down float64) []timeLabel {
	span := c.To.Sub(c.From)
	if span <= 0 {
		return nil
	}

	labels := make([]timeLabel, 0, timeSteps+1)
	widest := 0.0

	for i := range timeSteps + 1 {
		at := c.From.Add(span * time.Duration(i) / timeSteps)
		text := c.formatTime(at, span)

		widest = max(widest, textWidth(text))
		labels = append(labels, timeLabel{
			class: "", anchor: anchorMiddle, label: label{text: text, x: c.x(at), y: down},
		})
	}

	// Half of the last label hangs over the plot's right edge. One that needs
	// more than the room there ends at the edge and comes closer to its neighbor.
	room := widest + timeGap
	if widest/halves > edgeRoom {
		room += widest / halves

		labels[timeSteps].anchor = anchorEnd
	}

	for i := 1; i < timeSteps; i++ {
		labels[i].class = fitOf(room * timeSteps).shownFrom
	}

	labels[timeSteps/halves].class = fitOf(room * halves).shownFrom
	labels[timeSteps].class = fitOf(room).shownFrom

	return labels
}
