// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
)

// logger counts warnings.
type logger struct {
	// warnings receives each warning's message.
	warnings chan string
}

// fixed is a retention that never changes.
type fixed Retention

// unreadable is a retention that cannot be read.
type unreadable struct{}

// errRead is a sensor read failure.
var errRead = errors.New("read failed")

// errSend is a fan command failure.
var errSend = errors.New("send failed")

// Debug discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (logger) Debug(context.Context, string, ...any) {}

// Info discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (logger) Info(context.Context, string, ...any) {}

// Warn passes a warning's message on. It drops the message when nobody
// listens.
//
// Parameters:
//   - ctx: unused.
//   - msg: the message.
//   - args: unused.
func (l logger) Warn(_ context.Context, msg string, _ ...any) {
	select {
	case l.warnings <- msg:
	default:
	}
}

// Retention returns the retention.
//
// Returns:
//   - Retention: the retention.
//   - error: nil.
func (f fixed) Retention(context.Context) (Retention, error) {
	return Retention(f), nil
}

// Retention fails.
//
// Returns:
//   - Retention: the zero retention.
//   - error: a failure.
func (unreadable) Retention(context.Context) (Retention, error) {
	return Retention{}, errRead
}

// manualSample is a tick at timeMS that read every sensor and set 12%.
//
// Parameters:
//   - timeMS: the tick's time in Unix milliseconds.
//
// Returns:
//   - *control.Sample: the sample.
func manualSample(timeMS int64) *control.Sample {
	return &control.Sample{
		Time:         time.UnixMilli(timeMS),
		ReadErr:      nil,
		SendErr:      nil,
		Power:        &dcmi.PowerReading{Current: 112, Minimum: 0, Maximum: 0, Average: 0, Period: 0, Active: true},
		Command:      control.Command{Reason: "", Mode: control.ModeManual, Percent: 12, Send: true},
		Fans:         []control.Fan{{Name: "Fan1", RPM: 3600}, {Name: "Fan2", RPM: 3480}},
		Temperatures: nil,
		Decision:     control.Decision{Reason: "", ControlTemp: 56, Percent: 11, Handoff: false},
		Readings: control.Readings{
			CPUs: []float64{40, 42}, Inlet: 22, Exhaust: 31, HasInlet: true, HasExhaust: true,
		},
		Mode:    control.ModeManual,
		Percent: 12,
		Sent:    true,
		Passive: false,
	}
}

// failedSample is a tick at timeMS whose read failed and handed off.
//
// Parameters:
//   - timeMS: the tick's time in Unix milliseconds.
//
// Returns:
//   - *control.Sample: the sample.
func failedSample(timeMS int64) *control.Sample {
	return &control.Sample{
		Time: time.UnixMilli(timeMS), ReadErr: errRead, SendErr: nil, Power: nil, Fans: nil, Temperatures: nil,
		Command:  control.Command{Reason: control.ReasonReadFailed, Mode: control.ModeAuto, Percent: 0, Send: true},
		Decision: control.Decision{}, Readings: control.Readings{}, Mode: control.ModeAuto, Sent: true,
		Passive: false,
	}
}

// runWriter runs a writer until the test ends. Its time stands still in 1970.
// Samples from then are therefore never expired.
//
// Parameters:
//   - t: the test.
//   - store: the store.
//
// Returns:
//   - *Writer: the running writer.
//   - logger: its logger.
func runWriter(t *testing.T, store *Store) (*Writer, logger) {
	t.Helper()

	log := logger{warnings: make(chan string, 16)}
	writer := NewWriter(store, log, fixed{Raw: 24 * time.Hour, Rollup: 48 * time.Hour})
	writer.now = func() time.Time { return time.UnixMilli(0) }

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		writer.Run(ctx)
	}()

	t.Cleanup(func() {
		cancel()
		<-done
	})

	return writer, log
}

// TestWriterStores covers a normal and a failed tick reaching the database
// with their NULLs where nothing was read.
func TestWriterStores(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			writer, _ := runWriter(t, store)

			writer.Record("r730xd", manualSample(1000))
			writer.Record("r730xd", failedSample(2000))
			require.NoError(t, writer.Flush(t.Context()))

			var (
				cpuMax, cpuAvg, inlet, power, rpm, policy sql.NullFloat64
				command                                   sql.NullInt64
				mode                                      string
				readOK, sent                              bool
			)

			query := store.dialect.rebind(`SELECT cpu_max, cpu_avg, inlet, power_watts, fan_rpm, policy_percent,
			command_percent, mode, read_ok, sent
		FROM samples WHERE server = 'r730xd' AND time_ms = $1`)

			require.NoError(t, store.db.QueryRowContext(t.Context(), query, 1000).
				Scan(&cpuMax, &cpuAvg, &inlet, &power, &rpm, &policy, &command, &mode, &readOK, &sent))
			assert.InDelta(t, 42, cpuMax.Float64, 0)
			assert.InDelta(t, 41, cpuAvg.Float64, 0)
			assert.InDelta(t, 22, inlet.Float64, 0)
			assert.InDelta(t, 112, power.Float64, 0)
			assert.InDelta(t, 3540, rpm.Float64, 0)
			assert.InDelta(t, 11, policy.Float64, 0)
			assert.Equal(t, sql.NullInt64{Int64: 12, Valid: true}, command)
			assert.Equal(t, "manual", mode)
			assert.True(t, readOK)
			assert.True(t, sent)

			require.NoError(t, store.db.QueryRowContext(t.Context(), query, 2000).
				Scan(&cpuMax, &cpuAvg, &inlet, &power, &rpm, &policy, &command, &mode, &readOK, &sent))
			assert.False(t, cpuMax.Valid)
			assert.False(t, policy.Valid)
			assert.False(t, command.Valid)
			assert.Equal(t, "auto", mode)
			assert.False(t, readOK)
		})
	}
}

// TestWriterDrops covers a full queue: Record drops and counts the sample
// instead of blocking.
func TestWriterDrops(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			writer := NewWriter(store, logger{warnings: make(chan string, 1)}, fixed{Raw: time.Hour, Rollup: time.Hour})

			for i := range queueSize + 2 {
				writer.Record("r730xd", manualSample(int64(i)))
			}

			assert.Equal(t, uint64(2), writer.Dropped())
		})
	}
}

// TestWriterFails covers a failed write: the samples are counted as lost and
// the failure is logged.
func TestWriterFails(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			require.NoError(t, store.db.Close())

			writer, log := runWriter(t, store)
			writer.Record("r730xd", manualSample(1000))

			assert.ElementsMatch(t, []string{"Store maintenance failed", "Writing samples failed"},
				[]string{<-log.warnings, <-log.warnings})
			assert.Equal(t, uint64(1), writer.Failed())
		})
	}
}

// TestWriterCountsMaintenance covers what the writer tells about its maintenance
// passes. A pass that fails is counted and leaves the time of the last good one.
func TestWriterCountsMaintenance(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(10 * minute)

			writer := NewWriter(store, logger{warnings: make(chan string, 1)}, fixed{Raw: time.Hour, Rollup: time.Hour})
			writer.now = func() time.Time { return now }

			assert.Equal(t, time.UnixMilli(0), writer.LastMaintenance())
			assert.Zero(t, writer.MaintenanceFailures())

			writer.maintain(t.Context())

			assert.Equal(t, now, writer.LastMaintenance())
			assert.Zero(t, writer.MaintenanceFailures())

			finished := now
			now = now.Add(time.Hour)

			require.NoError(t, store.db.Close())
			writer.maintain(t.Context())

			assert.Equal(t, finished, writer.LastMaintenance())
			assert.Equal(t, uint64(1), writer.MaintenanceFailures())
		})
	}
}

// TestWriterWritesBacklog covers samples queued before a maintenance pass. The
// pass summarizes every one, however many batches they fill.
func TestWriterWritesBacklog(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			log := logger{warnings: make(chan string, 1)}
			writer := NewWriter(store, log, fixed{Raw: time.Hour, Rollup: time.Hour})
			writer.now = func() time.Time { return time.UnixMilli(10 * minute) }

			const backlog = 2*batchSize + 1

			// A failed tick has one reading, which keeps the writes short.
			for i := range backlog {
				writer.Record("r730xd", failedSample(int64(i)))
			}

			writer.maintain(t.Context())

			var samples, points int

			require.NoError(t, store.db.QueryRowContext(t.Context(), "SELECT samples FROM sample_rollups").Scan(&samples))
			require.NoError(t, store.db.QueryRowContext(t.Context(), "SELECT points FROM reading_rollups").Scan(&points))
			assert.Equal(t, backlog, count(t, store, "samples"))
			assert.Equal(t, backlog, samples)
			assert.Equal(t, backlog, points)
			assert.Empty(t, log.warnings)
		})
	}
}

// TestWriterWritesDuringMaintenance covers a sample queued during a
// maintenance pass. It is written before the pass ends.
func TestWriterWritesDuringMaintenance(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store := storeOf(t, backends[0])

		// SQLite has one connection. The pass waits for it.
		held, err := store.db.Conn(t.Context())
		require.NoError(t, err)

		writer := NewWriter(store, logger{warnings: make(chan string, 1)}, fixed{Raw: time.Hour, Rollup: time.Hour})
		done := make(chan struct{})

		go func() {
			defer close(done)

			writer.maintain(t.Context())
		}()

		synctest.Wait()
		writer.Record("r730xd", manualSample(time.Now().UnixMilli()))
		require.NoError(t, held.Close())
		<-done

		assert.Equal(t, 1, count(t, store, "samples"))
	})
}

// TestWriterStopsMaintenance covers stopping during a maintenance pass. The
// pass ends at once. It is neither logged nor counted. The queue is still
// written.
func TestWriterStopsMaintenance(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store := storeOf(t, backends[0])

		// SQLite has one connection. The pass waits for it.
		held, err := store.db.Conn(t.Context())
		require.NoError(t, err)

		log := logger{warnings: make(chan string, 1)}
		writer := NewWriter(store, log, fixed{Raw: time.Hour, Rollup: time.Hour})

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})

		go func() {
			defer close(done)

			writer.Run(ctx)
		}()

		synctest.Wait()
		require.Equal(t, int64(1), store.db.Stats().WaitCount, "the pass waits")

		writer.Record("r730xd", manualSample(1000))
		cancel()
		synctest.Wait()
		assert.Equal(t, int64(2), store.db.Stats().WaitCount, "the pass has ended and the write waits")

		require.NoError(t, held.Close())
		<-done

		assert.Empty(t, log.warnings)
		assert.Zero(t, writer.MaintenanceFailures())
		assert.Equal(t, time.UnixMilli(0), writer.LastMaintenance())
		assert.Equal(t, 1, count(t, store, "samples"))
	})
}

// TestWriterKeepsUnreadRetention covers a retention that cannot be read.
// Maintenance logs and counts it. A stopped writer does neither. The samples are
// still written.
func TestWriterKeepsUnreadRetention(t *testing.T) {
	t.Parallel()

	store := storeOf(t, backends[0])
	log := logger{warnings: make(chan string, 1)}
	writer := NewWriter(store, log, unreadable{})
	writer.Record("r730xd", manualSample(1000))

	writer.maintain(t.Context())

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	writer.Run(ctx)

	assert.Equal(t, "Store maintenance failed", <-log.warnings)
	assert.Zero(t, writer.Failed())
	assert.Equal(t, uint64(1), writer.MaintenanceFailures())
	assert.Equal(t, time.UnixMilli(0), writer.LastMaintenance())
}

// TestFlushFails covers a flush whose write fails returning the failure.
func TestFlushFails(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			writer, _ := runWriter(t, store)
			require.NoError(t, writer.Flush(t.Context()), "the writer has started")
			require.NoError(t, store.db.Close())

			for {
				writer.Record("r730xd", manualSample(1000))

				if writer.Flush(t.Context()) != nil {
					break
				}
			}

			assert.Positive(t, writer.Failed())
		})
	}
}

// TestWriterFinalWrite covers stopping. What is still queued is written. That
// holds even when the loop takes it from the queue after ctx ended.
func TestWriterFinalWrite(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			// Maintenance would write the queue first. It needs a retention.
			writer := NewWriter(store, logger{warnings: make(chan string, 1)}, unreadable{})
			writer.Record("r730xd", manualSample(1000))

			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			writer.Run(ctx)

			var count int

			require.NoError(t, store.db.QueryRowContext(t.Context(), "SELECT count(*) FROM samples").Scan(&count))
			assert.Equal(t, 1, count)
		})
	}
}

// TestFlushStopped covers a flush no writer answers.
func TestFlushStopped(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			writer := NewWriter(store, logger{warnings: make(chan string, 1)}, fixed{Raw: time.Hour, Rollup: time.Hour})

			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			require.ErrorIs(t, writer.Flush(ctx), errStopped)
		})
	}
}
