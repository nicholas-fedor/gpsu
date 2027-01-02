// Copyright (c) Nicholas Fedor 2027 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFormatTime covers time labels by the chart's range, with a 24-hour and a
// 12-hour clock. A chart without a time zone uses UTC.
func TestFormatTime(t *testing.T) {
	t.Parallel()

	chart := testChart()
	chart.Clock12 = true
	assert.Equal(t, "3:00 PM", chart.formatTime(start.Add(15*time.Hour), time.Hour))

	chart.Location, chart.Clock12 = nil, false
	assert.Equal(t, "15:00", chart.formatTime(start.Add(15*time.Hour), time.Hour))
	assert.Equal(t, "Wed 00:00", chart.formatTime(start, 7*24*time.Hour))
	assert.Equal(t, "10-21", chart.formatTime(start, 30*24*time.Hour))
}

// TestTimeLabels covers the time axis. Seven labels divide the range evenly. The
// first one always shows. Longer labels need a wider plot. One too long for the
// room past the plot's right edge ends at that edge.
func TestTimeLabels(t *testing.T) {
	t.Parallel()

	chart := testChart()
	labels := chart.timeLabels(194)
	require.Len(t, labels, 7)

	for i, want := range []string{"00:00", "04:00", "08:00", "12:00", "16:00", "20:00", "00:00"} {
		assert.Equal(t, want, labels[i].label.text)
		assert.InDelta(t, 100*float64(i)/6, labels[i].label.x, 1e-9)
		assert.InDelta(t, 194, labels[i].label.y, 0)
	}

	assert.Empty(t, labels[0].class)
	assert.Equal(t, anchorMiddle, labels[6].anchor)
	assert.Equal(t, fitOf(0).shownFrom, labels[3].class, "the middle one needs the least room")
	assert.Equal(t, fitOf(256).shownFrom, labels[1].class)
	assert.Equal(t, fitOf(0).shownFrom, labels[6].class)

	chart.To, chart.Clock12 = start.Add(7*24*time.Hour), true
	labels = chart.timeLabels(194)
	assert.Equal(t, "Wed 12:00 AM", labels[0].label.text)
	assert.Equal(t, fitOf(768).shownFrom, labels[1].class)
	assert.Equal(t, fitOf(256).shownFrom, labels[3].class)
	assert.Equal(t, anchorMiddle, labels[5].anchor)
	assert.Equal(t, anchorEnd, labels[6].anchor)

	chart.To = chart.From
	assert.Empty(t, chart.timeLabels(194), "an empty range has no labels")
}
