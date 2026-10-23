// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// clock is a time a test moves by hand.
type clock struct {
	// at is the current time.
	at time.Time
}

// now returns the clock's time.
//
// Returns:
//   - [time.Time]: the time.
func (c *clock) now() time.Time {
	return c.at
}

// TestTrackerStale covers readiness. A watched server is stale until its
// first successful tick. A failed tick does not count. A server goes stale
// after three intervals. It never goes stale sooner than half a minute.
func TestTrackerStale(t *testing.T) {
	t.Parallel()

	now := &clock{at: time.Unix(0, 0)}
	tracker := NewTracker(now.now)
	tracker.Watch("fast", time.Second)
	tracker.Watch("slow", time.Minute)

	assert.Equal(t, []string{"fast", "slow"}, tracker.Stale())

	tracker.Record("fast", &control.Sample{})
	tracker.Record("slow", &control.Sample{ReadErr: errors.New("timeout")})
	assert.Equal(t, []string{"slow"}, tracker.Stale())

	tracker.Record("slow", &control.Sample{})
	now.at = now.at.Add(29 * time.Second)
	assert.Empty(t, tracker.Stale(), "a short interval waits half a minute")

	now.at = now.at.Add(2 * time.Second)
	assert.Equal(t, []string{"fast"}, tracker.Stale())

	now.at = now.at.Add(3 * time.Minute)
	assert.Equal(t, []string{"fast", "slow"}, tracker.Stale())

	tracker.Record("unwatched", &control.Sample{})
	assert.Len(t, tracker.Stale(), 2, "an unwatched server is ignored")
}

// TestTrackerConnection covers the last hour's summary. It counts the reads
// and the errors and takes the 95th percentile of the read times. The last
// tick says whether the server is failing. Ticks older than an hour drop
// out.
func TestTrackerConnection(t *testing.T) {
	t.Parallel()

	now := &clock{at: time.Unix(0, 0)}
	tracker := NewTracker(now.now)
	tracker.Watch("r730xd", 10*time.Second)

	assert.Equal(t, Connection{Stale: true}, tracker.Connection("r730xd"))
	assert.Equal(t, Connection{}, tracker.Connection("unwatched"))

	for i := range 20 {
		now.at = now.at.Add(10 * time.Second)
		sample := &control.Sample{ReadDuration: time.Duration(i+1) * time.Millisecond}

		if i == 19 {
			sample.SendErr = errors.New("refused")
		}

		tracker.Record("r730xd", sample)
	}

	summary := tracker.Connection("r730xd")
	assert.Equal(t, 20, summary.Reads)
	assert.Equal(t, 1, summary.Errors)
	assert.Equal(t, 19*time.Millisecond, summary.ReadP95)
	assert.True(t, summary.Failing)
	assert.False(t, summary.Stale)
	assert.Equal(t, time.Unix(190, 0), summary.LastSuccess)

	now.at = now.at.Add(time.Hour + time.Second)
	tracker.Record("r730xd", &control.Sample{ReadDuration: 5 * time.Millisecond})

	summary = tracker.Connection("r730xd")
	assert.Equal(t, 1, summary.Reads, "ticks older than an hour drop out")
	assert.Equal(t, 5*time.Millisecond, summary.ReadP95)
	assert.False(t, summary.Failing)
}

// TestTrackerForget covers a server that left. It is no longer stale.
func TestTrackerForget(t *testing.T) {
	t.Parallel()

	now := &clock{at: time.Unix(0, 0)}
	tracker := NewTracker(now.now)
	tracker.Watch("r730xd", time.Second)
	tracker.Watch("r720", time.Second)

	tracker.Forget("r720")
	assert.Equal(t, []string{"r730xd"}, tracker.Stale())
}
