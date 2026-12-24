// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"regexp"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// minute is one minute in milliseconds.
const minute = int64(time.Minute / time.Millisecond)

// idle does nothing between maintenance statements.
func idle() {}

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

// planOf returns the steps of a SQLite statement's query plan.
//
// Parameters:
//   - t: the test.
//   - store: a SQLite store.
//   - query: the statement, with $1-style placeholders.
//   - args: its arguments.
//
// Returns:
//   - []string: each step's detail, in plan order.
func planOf(t *testing.T, store *Store, query string, args ...any) []string {
	t.Helper()

	rows, err := store.db.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+store.dialect.rebind(query), args...)
	require.NoError(t, err)

	defer func() { assert.NoError(t, rows.Close()) }()

	var steps []string

	for rows.Next() {
		var (
			id, parent, unused int
			detail             string
		)

		require.NoError(t, rows.Scan(&id, &parent, &unused, &detail))
		steps = append(steps, detail)
	}

	require.NoError(t, rows.Err())

	return steps
}

// TestMaintainRollsUp covers summaries. A bucket is summarized once it ended
// five minutes ago. A summary covers every sample in its bucket. NULLs are skipped. Each bucket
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

			require.NoError(t, store.Maintain(t.Context(), time.UnixMilli(14*minute), retention, idle))
			assert.Equal(t, 2, count(t, store, "sample_rollups"), "the bucket from 5 to 10 minutes ended 4 minutes ago")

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

			newest := func() int64 {
				var bucketMS int64

				require.NoError(t, store.db.QueryRowContext(t.Context(), "SELECT max(bucket_ms) FROM reading_rollups").
					Scan(&bucketMS))

				return bucketMS
			}

			assert.Zero(t, newest(), "readings wait as long as samples")

			insert(t, store, rowOf("r730xd", manualSample(3*minute)))
			require.NoError(t, store.Maintain(t.Context(), time.UnixMilli(15*minute), retention, idle))
			assert.Equal(t, 5*minute, newest())

			require.NoError(t, store.db.QueryRowContext(t.Context(),
				"SELECT samples FROM sample_rollups WHERE server = 'r730xd' AND bucket_ms = 0").Scan(&samples))
			assert.Equal(t, 2, samples, "a summarized bucket is not summarized again")
			assert.Equal(t, 3, count(t, store, "sample_rollups"))
		})
	}
}

// TestMaintainDeletesOld covers retention: samples, readings, and summaries
// older than their retention are deleted. Notification history is kept as
// long as the summaries. A server whose reads all failed has samples and no
// readings. Its samples and summaries expire too.
func TestMaintainDeletesOld(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			retention := Retention{Raw: 10 * time.Minute, Rollup: 30 * time.Minute}

			insert(t, store,
				rowOf("r730xd", sensorSample(1*minute, 50)),
				rowOf("r730xd", sensorSample(21*minute, 50)),
				rowOf("r720", failedSample(1*minute)),
			)

			for i, at := range []int64{1 * minute, 21 * minute} {
				require.NoError(t, store.SaveNotification(t.Context(), &NotificationRecord{
					Time: time.UnixMilli(at), ID: string(rune('a' + i)), Server: "", Title: "t", Deliveries: "[]",
					Severity: 1,
				}))
			}

			before := func(table, column string, at int64) int {
				var rows int

				require.NoError(t, store.db.QueryRowContext(t.Context(),
					"SELECT count(*) FROM "+table+" WHERE "+column+" < $1", at).Scan(&rows))

				return rows
			}

			require.Positive(t, before("readings", "time_ms", 10*minute))

			require.NoError(t, store.Maintain(t.Context(), time.UnixMilli(30*minute), retention, idle))

			assert.Equal(t, 1, count(t, store, "samples"), "the samples at 1 minute are past 10 minutes")
			assert.Zero(t, before("readings", "time_ms", 10*minute))
			assert.Positive(t, count(t, store, "readings"))
			assert.Equal(t, 3, count(t, store, "sample_rollups"), "both servers' buckets at 0 and one at 20")
			assert.Positive(t, before("reading_rollups", "bucket_ms", 10*minute))

			require.NoError(t, store.Maintain(t.Context(), time.UnixMilli(40*minute), retention, idle))
			assert.Equal(t, 0, count(t, store, "samples"))
			assert.Equal(t, 0, count(t, store, "readings"))
			assert.Equal(t, 1, count(t, store, "sample_rollups"), "the buckets at 0 are past 30 minutes")
			assert.Zero(t, before("reading_rollups", "bucket_ms", 10*minute))
			assert.Positive(t, count(t, store, "reading_rollups"))
			assert.Equal(t, 1, count(t, store, "notification_history"))
		})
	}
}

// TestMaintainSeeksKeys covers the SQLite plan of every maintenance query and
// statement. None scans a whole table of samples, readings, or summaries. A
// pass then costs the same whatever the history holds.
func TestMaintainSeeksKeys(t *testing.T) {
	t.Parallel()

	store := openStore(t, DriverSQLite, sqliteSource(t))
	fullScan := regexp.MustCompile(`^SCAN (samples|readings|sample_rollups|reading_rollups)( |$)`)

	for name, statement := range map[string]struct {
		query string
		args  []any
	}{
		"list servers":           {query: listServers("samples"), args: nil},
		"list rolled up servers": {query: listServers("sample_rollups"), args: nil},
		"roll up samples":        {query: rollUpSamples, args: []any{"r730xd", 5 * minute, 60 * minute}},
		"roll up readings":       {query: rollUpReadings, args: []any{1, 5 * minute, 60 * minute}},
		"expire samples":         {query: expireSamples, args: []any{"r730xd", minute}},
		"expire readings":        {query: expireReadings, args: []any{1, minute}},
		"expire sample rollups":  {query: expireSampleRollups, args: []any{"r730xd", minute}},
		"expire reading rollups": {query: expireReadingRollups, args: []any{1, minute}},
	} {
		steps := planOf(t, store, statement.query, statement.args...)
		require.NotEmpty(t, steps, name)

		for _, step := range steps {
			assert.NotRegexp(t, fullScan, step, "%s: %v", name, steps)
		}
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
			require.Error(t, store.Maintain(ctx, time.UnixMilli(0), retention, idle))

			require.NoError(t, store.db.Close())
			require.Error(t, store.Maintain(t.Context(), time.UnixMilli(0), retention, idle))
		})
	}
}

// TestMaintainPauses covers the work done between statements. It runs before
// each server's statement. It can use the store, which has one connection in
// SQLite.
func TestMaintainPauses(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			insert(t, store, rowOf("r730xd", manualSample(1*minute)), rowOf("r720", manualSample(1*minute)))

			var summaries []int

			between := func() { summaries = append(summaries, count(t, store, "sample_rollups")) }

			require.NoError(t, store.Maintain(t.Context(), time.UnixMilli(10*minute),
				Retention{Raw: time.Hour, Rollup: time.Hour}, between))
			assert.Contains(t, summaries, 0)
			assert.Contains(t, summaries, 1, "one server is summarized and the other is not")
			assert.Contains(t, summaries, 2)
		})
	}
}

// TestMaintainBounds covers a statement that never ends. It fails after a
// minute. The work done before it does not count.
func TestMaintainBounds(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store := storeOf(t, backends[0])

		// SQLite has one connection. The statement waits for it.
		held, err := store.db.Conn(t.Context())
		require.NoError(t, err)

		start := time.Now()
		err = store.Maintain(t.Context(), start, Retention{Raw: time.Hour, Rollup: time.Hour},
			func() { time.Sleep(time.Hour) })

		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Equal(t, time.Hour+time.Minute, time.Since(start))
		require.NoError(t, held.Close())
	})
}

// TestMaintainKeepsProgress covers passes that fail partway. Each keeps what it
// finished. Nothing is deleted before every summary is written.
func TestMaintainKeepsProgress(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			insert(t, store, rowOf("r730xd", sensorSample(1*minute, 50)))

			readings := count(t, store, "readings")
			require.Positive(t, readings)

			// The sample is past its retention. Its summaries are not.
			failWithout := func(table string) {
				require.NoError(t, store.exec(t.Context(), store.db, "ALTER TABLE "+table+" RENAME TO missing"))
				require.Error(t, store.Maintain(t.Context(), time.UnixMilli(120*minute),
					Retention{Raw: time.Hour, Rollup: 24 * time.Hour}, idle))
				require.NoError(t, store.exec(t.Context(), store.db, "ALTER TABLE missing RENAME TO "+table))
			}

			failWithout("reading_rollups")
			assert.Equal(t, 1, count(t, store, "sample_rollups"), "the summary written stays")
			assert.Equal(t, 1, count(t, store, "samples"))
			assert.Equal(t, readings, count(t, store, "readings"), "readings without a summary stay")

			failWithout("notification_history")
			assert.Equal(t, readings, count(t, store, "reading_rollups"), "the next pass writes the rest")
			assert.Zero(t, count(t, store, "samples"))
			assert.Zero(t, count(t, store, "readings"), "readings deleted before the failure stay deleted")
		})
	}
}
