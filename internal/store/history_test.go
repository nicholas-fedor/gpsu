// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
		})
	}
}
