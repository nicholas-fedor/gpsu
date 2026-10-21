// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// Writer stores the controllers' samples from a queue, so recording never
// blocks a controller.
type Writer struct {
	// store is the database.
	store *Store

	// log records write failures.
	log control.Logger

	// now returns the current time, for retention.
	now func() time.Time

	// rows is the queue of samples to write.
	rows chan sampleRow

	// flushes asks the writer to write the queue now.
	flushes chan chan error

	// retention is how long samples and summaries are kept.
	retention Retention

	// dropped counts samples that found the queue full.
	dropped atomic.Uint64

	// failed counts samples a write lost.
	failed atomic.Uint64
}

// Retention is how long samples and summaries are kept.
type Retention struct {
	// Raw is how long every tick's sample is kept.
	Raw time.Duration

	// Rollup is how long the five-minute summaries are kept.
	Rollup time.Duration
}

// sampleRow is one sample as stored. Pointers are NULL when nil.
type sampleRow struct {
	cpuMax         *float64
	cpuAvg         *float64
	inlet          *float64
	exhaust        *float64
	powerWatts     *float64
	fanRPM         *float64
	controlTemp    *float64
	policyPercent  *float64
	commandPercent *int64
	server         string
	mode           string
	reason         string
	timeMS         int64
	readOK         bool
	sendOK         bool
	sent           bool
	observe        bool
}

// Writer limits.
const (
	// queueSize is how many samples wait for the writer before new ones are
	// dropped: minutes of ticks for a handful of servers.
	queueSize = 1024

	// batchSize is the most samples written in one transaction.
	batchSize = 256

	// maintainEvery is how often summaries are rolled up and old rows
	// deleted.
	maintainEvery = time.Hour

	// operationTimeout bounds one write or one maintenance pass.
	operationTimeout = 5 * time.Second
)

// keyError is the log key of an error.
const keyError = "error"

var _ control.Recorder = (*Writer)(nil)

// errStopped reports a flush that the writer did not answer before ctx ended.
var errStopped = errors.New("store: writer did not flush")

// NewWriter returns a writer for a store. It writes once [Writer.Run] runs.
//
// Parameters:
//   - store: the database.
//   - log: records write failures.
//   - retention: how long samples and summaries are kept.
//
// Returns:
//   - *Writer: the writer.
func NewWriter(store *Store, log control.Logger, retention Retention) *Writer {
	return &Writer{
		store:     store,
		log:       log,
		now:       time.Now,
		rows:      make(chan sampleRow, queueSize),
		flushes:   make(chan chan error),
		retention: retention,
		dropped:   atomic.Uint64{},
		failed:    atomic.Uint64{},
	}
}

// Dropped returns how many samples found the queue full.
//
// Returns:
//   - uint64: the count.
func (w *Writer) Dropped() uint64 {
	return w.dropped.Load()
}

// Failed returns how many samples a failed write lost.
//
// Returns:
//   - uint64: the count.
func (w *Writer) Failed() uint64 {
	return w.failed.Load()
}

// Flush writes every queued sample now. Run must be running.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: the write's failure, or errStopped when ctx ends first.
func (w *Writer) Flush(ctx context.Context) error {
	done := make(chan error, 1)

	select {
	case w.flushes <- done:
	case <-ctx.Done():
		return fmt.Errorf("%w: %w", errStopped, ctx.Err())
	}

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return fmt.Errorf("%w: %w", errStopped, ctx.Err())
	}
}

// Record queues a sample, or drops and counts it when the queue is full. It
// never blocks and never panics.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample, copied before Record returns.
func (w *Writer) Record(server string, sample *control.Sample) {
	select {
	case w.rows <- rowOf(server, sample):
	default:
		w.dropped.Add(1)
	}
}

// Run writes queued samples and keeps the retention until ctx ends, then
// writes what is still queued. Each write has its own deadline rather than
// ctx's, so a sample taken from the queue as ctx ends is still written.
//
// Parameters:
//   - ctx: ends the writer.
func (w *Writer) Run(ctx context.Context) {
	w.maintain(ctx)

	ticker := time.NewTicker(maintainEvery)
	defer ticker.Stop()

	for {
		select {
		case row := <-w.rows:
			w.report(ctx, w.writeBatch(ctx, w.drain([]sampleRow{row}, batchSize)))
		case done := <-w.flushes:
			err := w.writeBatch(ctx, w.drain(nil, queueSize))
			w.report(ctx, err)

			done <- err
		case <-ticker.C:
			w.maintain(ctx)
		case <-ctx.Done():
			w.report(ctx, w.writeBatch(ctx, w.drain(nil, queueSize)))

			return
		}
	}
}

// drain takes queued rows without waiting.
//
// Parameters:
//   - rows: rows already taken.
//   - limit: the most rows to return.
//
// Returns:
//   - []sampleRow: the rows.
func (w *Writer) drain(rows []sampleRow, limit int) []sampleRow {
	for len(rows) < limit {
		select {
		case row := <-w.rows:
			rows = append(rows, row)
		default:
			return rows
		}
	}

	return rows
}

// maintain rolls up finished buckets and deletes rows past their retention,
// logging any failure.
//
// Parameters:
//   - ctx: the writer's context, whose values are kept.
func (w *Writer) maintain(ctx context.Context) {
	opCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), operationTimeout)
	defer cancel()

	err := w.store.Maintain(opCtx, w.now(), w.retention)
	if err != nil {
		w.log.Warn(ctx, "Store maintenance failed", keyError, err)
	}
}

// report logs a failed write.
//
// Parameters:
//   - ctx: the writer's context.
//   - err: the write's failure, or nil.
func (w *Writer) report(ctx context.Context, err error) {
	if err != nil {
		w.log.Warn(ctx, "Writing samples failed", keyError, err)
	}
}

// writeBatch writes rows in one transaction, counting the rows a failure
// loses.
//
// Parameters:
//   - ctx: the writer's context, whose values are kept.
//   - rows: the rows.
//
// Returns:
//   - error: the failure.
func (w *Writer) writeBatch(ctx context.Context, rows []sampleRow) error {
	if len(rows) == 0 {
		return nil
	}

	opCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), operationTimeout)
	defer cancel()

	err := w.store.insertSamples(opCtx, rows)
	if err != nil {
		w.failed.Add(uint64(len(rows)))

		return fmt.Errorf("%d samples: %w", len(rows), err)
	}

	return nil
}

// insertSamples writes rows in one transaction. A row for a server and time
// already stored is skipped.
//
// Parameters:
//   - ctx: cancellation.
//   - rows: the rows.
//
// Returns:
//   - error: a failed statement.
func (s *Store) insertSamples(ctx context.Context, rows []sampleRow) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}

	err = s.insertRows(ctx, tx, rows)
	if err == nil {
		err = tx.Commit()
	}

	if err != nil {
		return errors.Join(fmt.Errorf("store: insert samples: %w", err), tx.Rollback())
	}

	return nil
}

// insertRows inserts rows within a transaction.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - rows: the rows.
//
// Returns:
//   - error: a failed statement.
func (s *Store) insertRows(ctx context.Context, tx *sql.Tx, rows []sampleRow) error {
	statement, err := tx.PrepareContext(ctx, s.dialect.rebind(`INSERT INTO samples (
		server, time_ms, cpu_max, cpu_avg, inlet, exhaust, power_watts, fan_rpm, control_temp,
		policy_percent, command_percent, mode, reason, read_ok, send_ok, sent, observe
	) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
	ON CONFLICT DO NOTHING`))
	if err != nil {
		return fmt.Errorf("prepare: %w", err)
	}

	defer statement.Close()

	for i := range rows {
		row := &rows[i]

		_, err = statement.ExecContext(ctx,
			row.server, row.timeMS, row.cpuMax, row.cpuAvg, row.inlet, row.exhaust, row.powerWatts, row.fanRPM,
			row.controlTemp, row.policyPercent, row.commandPercent, row.mode, row.reason,
			row.readOK, row.sendOK, row.sent, row.observe)
		if err != nil {
			return fmt.Errorf("insert: %w", err)
		}
	}

	return nil
}

// rowOf converts a sample to its row.
//
// Parameters:
//   - server: the server's name.
//   - sample: the sample.
//
// Returns:
//   - sampleRow: the row.
func rowOf(server string, sample *control.Sample) sampleRow {
	row := sampleRow{
		cpuMax: nil, cpuAvg: nil, inlet: nil, exhaust: nil, powerWatts: nil, fanRPM: nil, controlTemp: nil,
		policyPercent: nil, commandPercent: nil,
		server: server, mode: string(sample.Mode), reason: string(sample.Command.Reason),
		timeMS: sample.Time.UnixMilli(), readOK: sample.ReadErr == nil, sendOK: sample.SendErr == nil,
		sent: sample.Sent, observe: sample.Observe,
	}

	if sample.ReadErr == nil {
		readings := sample.Readings
		if len(readings.CPUs) > 0 {
			row.cpuMax = new(slices.Max(readings.CPUs))
			row.cpuAvg = new(mean(readings.CPUs))
		}

		if readings.HasInlet {
			row.inlet = new(readings.Inlet)
		}

		if readings.HasExhaust {
			row.exhaust = new(readings.Exhaust)
		}

		row.controlTemp = new(sample.Decision.ControlTemp)
		row.policyPercent = new(sample.Decision.Percent)
	}

	if sample.Power != nil {
		row.powerWatts = new(float64(sample.Power.Current))
	}

	if len(sample.Fans) > 0 {
		rpm := make([]float64, 0, len(sample.Fans))
		for _, fan := range sample.Fans {
			rpm = append(rpm, fan.RPM)
		}

		row.fanRPM = new(mean(rpm))
	}

	if sample.Mode == control.ModeManual {
		row.commandPercent = new(int64(sample.Command.Percent))
	}

	return row
}

// mean returns the average of values.
//
// Parameters:
//   - values: at least one value.
//
// Returns:
//   - float64: the average.
func mean(values []float64) float64 {
	var sum float64

	for _, value := range values {
		sum += value
	}

	return sum / float64(len(values))
}
