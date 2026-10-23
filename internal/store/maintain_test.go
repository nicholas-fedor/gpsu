// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// minute is one minute in milliseconds.
const minute = int64(time.Minute / time.Millisecond)

// insert stores samples directly.
//
// Parameters:
//   - t: the test.
//   - store: the store.
//   - rows: the rows.
func insert(t *testing.T, store *Store, rows ...sampleRow) {
	t.Helper()

	require.NoError(t, store.insertSamples(t.Context(), rows))
}

// count returns the rows of a table.
//
// Parameters:
//   - t: the test.
//   - store: the store.
//   - table: the table.
//
// Returns:
//   - int: the count.
func count(t *testing.T, store *Store, table string) int {
	t.Helper()

	var rows int

	require.NoError(t, store.db.QueryRowContext(t.Context(), "SELECT count(*) FROM "+table).Scan(&rows))

	return rows
}

// TestMaintainRollsUp covers summaries. Only finished buckets are summarized.
// A summary covers every sample in its bucket. NULLs are skipped. Each bucket
// is summarized once.
func TestMaintainRollsUp(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			retention := Retention{Raw: 24 * time.Hour, Rollup: 48 * time.Hour}

			insert(t, store,
				rowOf("r730xd", manualSample(1*minute)),
				rowOf("r730xd", failedSample(2*minute)),
				rowOf("r730xd", manualSample(6*minute)),
				rowOf("r720", manualSample(1*minute)),
			)

			require.NoError(t, store.Maintain(t.Context(), time.UnixMilli(7*minute), retention))
			assert.Equal(t, 2, count(t, store, "sample_rollups"), "the bucket from 5 to 10 minutes is not finished")

			var (
				samples, manual, failed int
				cpuMax, command         sql.NullFloat64
			)

			require.NoError(t, store.db.QueryRowContext(t.Context(), `SELECT samples, manual_ticks, failed_ticks, cpu_max,
		command_percent FROM sample_rollups WHERE server = 'r730xd' AND bucket_ms = 0`).
				Scan(&samples, &manual, &failed, &cpuMax, &command))
			assert.Equal(t, 2, samples)
			assert.Equal(t, 1, manual)
			assert.Equal(t, 1, failed)
			assert.InDelta(t, 42, cpuMax.Float64, 0)
			assert.InDelta(t, 12, command.Float64, 0, "the auto tick has no command")

			insert(t, store, rowOf("r730xd", manualSample(3*minute)))
			require.NoError(t, store.Maintain(t.Context(), time.UnixMilli(11*minute), retention))

			require.NoError(t, store.db.QueryRowContext(t.Context(),
				"SELECT samples FROM sample_rollups WHERE server = 'r730xd' AND bucket_ms = 0").Scan(&samples))
			assert.Equal(t, 2, samples, "a summarized bucket is not summarized again")
			assert.Equal(t, 3, count(t, store, "sample_rollups"))
		})
	}
}

// TestMaintainDeletesOld covers retention: samples and summaries older than
// their retention are deleted. Notification history is kept as long as the
// summaries.
func TestMaintainDeletesOld(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			retention := Retention{Raw: 10 * time.Minute, Rollup: 30 * time.Minute}

			insert(t, store, rowOf("r730xd", manualSample(1*minute)), rowOf("r730xd", manualSample(21*minute)))

			for i, at := range []int64{1 * minute, 21 * minute} {
				require.NoError(t, store.SaveNotification(t.Context(), &NotificationRecord{
					Time: time.UnixMilli(at), ID: string(rune('a' + i)), Server: "", Title: "t", Deliveries: "[]",
					Severity: 1,
				}))
			}

			require.NoError(t, store.Maintain(t.Context(), time.UnixMilli(25*minute), retention))

			assert.Equal(t, 1, count(t, store, "samples"))
			assert.Equal(t, 2, count(t, store, "sample_rollups"))

			require.NoError(t, store.Maintain(t.Context(), time.UnixMilli(40*minute), retention))
			assert.Equal(t, 0, count(t, store, "samples"))
			assert.Equal(t, 1, count(t, store, "sample_rollups"), "the bucket at 0 is past 30 minutes")
			assert.Equal(t, 1, count(t, store, "notification_history"))
		})
	}
}

// TestMaintainFails covers a canceled and a closed database.
func TestMaintainFails(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			retention := Retention{Raw: time.Hour, Rollup: time.Hour}

			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			require.Error(t, store.Maintain(ctx, time.UnixMilli(0), retention))

			require.NoError(t, store.db.Close())
			require.Error(t, store.Maintain(t.Context(), time.UnixMilli(0), retention))
		})
	}
}
