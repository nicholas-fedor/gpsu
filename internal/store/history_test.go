// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// TestSamplesAndRollups covers reading a server's history. Only the server's
// own points within the span come back. They come oldest first and stop at
// the limit. Unread values are nil.
func TestSamplesAndRollups(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			insert(t, store,
				rowOf("r730xd", manualSample(1*minute)),
				rowOf("r730xd", failedSample(2*minute)),
				rowOf("r730xd", manualSample(6*minute)),
				rowOf("r720", manualSample(1*minute)),
			)
			require.NoError(t, store.Maintain(t.Context(), time.UnixMilli(15*minute),
				Retention{Raw: time.Hour, Rollup: time.Hour}, idle))

			samples, err := store.Samples(t.Context(), Span{
				Server: "r730xd", From: time.UnixMilli(0), To: time.UnixMilli(6 * minute), Limit: 10,
			})
			require.NoError(t, err)
			require.Len(t, samples, 2)

			assert.Equal(t, time.UnixMilli(1*minute), samples[0].Time)
			require.NotNil(t, samples[0].CPUMax)
			assert.InDelta(t, 42, *samples[0].CPUMax, 0)
			require.NotNil(t, samples[0].CommandPercent)
			assert.InDelta(t, 12, *samples[0].CommandPercent, 0)
			assert.Equal(t, 1, samples[0].ManualTicks)
			assert.Zero(t, samples[0].FailedTicks)

			assert.Nil(t, samples[1].CPUMax)
			assert.Nil(t, samples[1].CommandPercent)
			assert.Zero(t, samples[1].ManualTicks)
			assert.Equal(t, 1, samples[1].FailedTicks)

			limited, err := store.Samples(t.Context(), Span{
				Server: "r730xd", From: time.UnixMilli(0), To: time.UnixMilli(time.Hour.Milliseconds()), Limit: 1,
			})
			require.NoError(t, err)
			assert.Len(t, limited, 1)

			rollups, err := store.Rollups(t.Context(), Span{
				Server: "r730xd", From: time.UnixMilli(0), To: time.UnixMilli(time.Hour.Milliseconds()), Limit: 10,
			})
			require.NoError(t, err)
			require.Len(t, rollups, 2)
			assert.Equal(t, 2, rollups[0].Samples)
			assert.Equal(t, 1, rollups[0].FailedTicks)
			assert.Equal(t, time.UnixMilli(5*minute), rollups[1].Time)

			empty, err := store.Rollups(t.Context(), Span{
				Server: "missing", From: time.UnixMilli(0), To: time.UnixMilli(minute), Limit: 10,
			})
			require.NoError(t, err)
			assert.Empty(t, empty)
		})
	}
}

// TestControl covers how much of its time the iDRAC ran a server's fans. A tick
// counts when it handed off or was passive. So does one that failed to repeat a
// handoff. One that failed to take the fans back doesn't. Neither do the ticks
// after it until a command succeeds. The samples and the summaries give the same
// counts. The summaries also cover ticks not summarized yet. Another server's
// ticks and those outside the window don't count.
func TestControl(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			passive, unknown := manualSample(7*minute), manualSample(8*minute)
			passive.Passive, unknown.Mode = true, control.ModeUnknown

			takeover, repeated := manualSample(6*minute), failedSample(21*minute)
			takeover.Mode, takeover.SendErr, takeover.Sent = control.ModeAuto, errSend, false
			takeover.Unsettled = true
			repeated.SendErr, repeated.Sent = errSend, false

			// The reads fail next, and so does the handoff. The takeover may still
			// have worked.
			doubtful := failedSample(6*minute + 1)
			doubtful.SendErr, doubtful.Sent, doubtful.Unsettled = errSend, false, true

			insert(t, store,
				rowOf("r730xd", manualSample(1*minute)), rowOf("r730xd", failedSample(2*minute)),
				rowOf("r730xd", takeover), rowOf("r730xd", doubtful), rowOf("r730xd", passive), rowOf("r730xd", unknown),
				rowOf("r730xd", manualSample(9*minute)),
				rowOf("r730xd", repeated), rowOf("r730xd", failedSample(31*minute)),
				rowOf("r720", failedSample(1*minute)),
			)
			require.NoError(t, store.Maintain(t.Context(), time.UnixMilli(15*minute),
				Retention{Raw: time.Hour, Rollup: time.Hour}, idle))
			require.Equal(t, 3, count(t, store, "sample_rollups"), "the tick at 21 minutes has no summary")

			window := Window{From: time.UnixMilli(0), To: time.UnixMilli(30 * minute), Step: SummaryLength}
			want := []ControlBucket{
				{Time: time.UnixMilli(0), Ticks: 2, IDRACTicks: 1},
				{Time: time.UnixMilli(5 * minute), Ticks: 5, IDRACTicks: 1},
				{Time: time.UnixMilli(20 * minute), Ticks: 1, IDRACTicks: 1},
			}

			samples, err := store.SampleControl(t.Context(), "r730xd", window)
			require.NoError(t, err)
			assert.Equal(t, want, samples)

			rollups, err := store.RollupControl(t.Context(), "r730xd", window)
			require.NoError(t, err)
			assert.Equal(t, want, rollups)

			window.Step = 10 * time.Minute
			rollups, err = store.RollupControl(t.Context(), "r730xd", window)
			require.NoError(t, err)
			require.Len(t, rollups, 2)
			assert.Equal(t, ControlBucket{Time: time.UnixMilli(0), Ticks: 7, IDRACTicks: 2}, rollups[0])

			none, err := store.RollupControl(t.Context(), "missing", window)
			require.NoError(t, err)
			assert.Empty(t, none)
		})
	}
}

// TestHistoryClosed covers a closed database failing.
func TestHistoryClosed(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			require.NoError(t, store.db.Close())

			_, err := store.Samples(t.Context(), Span{Server: "a", From: time.UnixMilli(0), To: time.UnixMilli(1), Limit: 1})
			require.Error(t, err)

			_, err = store.SampleControl(t.Context(), "a", Window{From: time.UnixMilli(0), To: time.UnixMilli(1), Step: 1})
			require.Error(t, err)
		})
	}
}
