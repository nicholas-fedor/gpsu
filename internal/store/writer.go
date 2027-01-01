// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync/atomic"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// Writer stores the controllers' samples from a queue. Recording then never
// blocks a controller.
type Writer struct {
	// store is the database.
	store *Store

	// log records write failures.
	log control.Logger

	// now returns the current time for retention checks.
	now func() time.Time

	// rows is the queue of samples to write.
	rows chan sampleRow

	// flushes asks the writer to write the queue now.
	flushes chan chan error

	// kept says how long samples and summaries are kept.
	kept Retentions

	// dropped counts samples that found the queue full.
	dropped atomic.Uint64

	// failed counts samples a write lost.
	failed atomic.Uint64

	// maintenanceFailures counts maintenance passes that failed.
	maintenanceFailures atomic.Uint64

	// lastMaintenance is when a maintenance pass last succeeded, in Unix
	// milliseconds.
	lastMaintenance atomic.Int64
}

// Retentions says how long samples and summaries are kept. An admin may
// change it while gpsu runs.
type Retentions interface {
	// Retention returns how long samples and summaries are kept now.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - Retention: the retention.
	//   - error: a failed query.
	Retention(ctx context.Context) (Retention, error)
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
	readings       []reading
	timeMS         int64
	readOK         bool
	sendOK         bool
	sent           bool
	passive        bool
	unsettled      bool
}

// reading is one value of a sample's series.
type reading struct {
	// ref is the series.
	ref seriesRef

	// label is the sensor's name, or "".
	label string

	// value is the reading.
	value float64
}

// seriesRef names a series by its server, metric, and key.
type seriesRef struct {
	// server is the server's name.
	server string

	// metric is what the series measures.
	metric Metric

	// key tells apart a metric's series, or is "".
	key string
}

// seriesEntry is a stored series as cached.
type seriesEntry struct {
	// label is the label stored.
	label string

	// id identifies the series.
	id int64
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

	// serverReadings is the most readings of a whole server in one sample.
	serverReadings = 11

	// operationTimeout bounds one read or write.
	operationTimeout = 5 * time.Second
)

// keyError is the log key of an error.
const keyError = "error"

var _ control.Recorder = (*Writer)(nil)

// temperatureMetrics maps a temperature sensor's role to its metric.
var temperatureMetrics = map[control.Role]Metric{
	control.RoleCPU:     MetricCPUTemperature,
	control.RoleInlet:   MetricInletTemperature,
	control.RoleExhaust: MetricExhaustTemperature,
}

// errStopped reports a flush that the writer did not answer before ctx ended.
var errStopped = errors.New("store: writer did not flush")

// NewWriter returns a writer for a store. It writes once [Writer.Run] runs.
//
// Parameters:
//   - store: the database.
//   - log: records write failures.
//   - kept: says how long samples and summaries are kept.
//
// Returns:
//   - *Writer: the writer.
func NewWriter(store *Store, log control.Logger, kept Retentions) *Writer {
	return &Writer{
		store:   store,
		log:     log,
		now:     time.Now,
		rows:    make(chan sampleRow, queueSize),
		flushes: make(chan chan error),
		kept:    kept,
		dropped: atomic.Uint64{},
		failed:  atomic.Uint64{},

		maintenanceFailures: atomic.Uint64{},
		lastMaintenance:     atomic.Int64{},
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

// LastMaintenance returns when a maintenance pass last succeeded.
//
// Returns:
//   - [time.Time]: the time, or the Unix epoch when none has succeeded yet.
func (w *Writer) LastMaintenance() time.Time {
	return time.UnixMilli(w.lastMaintenance.Load())
}

// MaintenanceFailures returns how many maintenance passes failed. A pass that
// stopping the writer cut short is not a failure.
//
// Returns:
//   - uint64: the count.
func (w *Writer) MaintenanceFailures() uint64 {
	return w.maintenanceFailures.Load()
}

// Record queues a sample. When the queue is full, it drops and counts the
// sample instead. It never blocks and never panics.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample. Record copies it before it returns.
func (w *Writer) Record(server string, sample *control.Sample) {
	select {
	case w.rows <- rowOf(server, sample):
	default:
		w.dropped.Add(1)
	}
}

// Run writes queued samples and keeps the retention until ctx ends. It then
// writes what is still queued. Each write has its own deadline rather than
// ctx's. A sample taken from the queue as ctx ends is therefore still
// written.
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

// maintain runs a maintenance pass and records how it ended. It logs and counts
// a failure. A pass that stopping the writer cut short is neither. The next pass
// does what this one left.
//
// Parameters:
//   - ctx: the writer's context.
func (w *Writer) maintain(ctx context.Context) {
	err := w.pass(ctx)

	switch {
	case err == nil:
		w.lastMaintenance.Store(w.now().UnixMilli())
	case ctx.Err() == nil:
		w.maintenanceFailures.Add(1)
		w.log.Warn(ctx, "Store maintenance failed", keyError, err)
	default:
	}
}

// pass rolls up finished buckets and deletes rows past their retention. It
// writes the queue before each statement. The first summary then covers every
// sample queued before the pass. The queue stays short during a long one. A
// retention it cannot read leaves every row.
//
// Parameters:
//   - ctx: the writer's context. Its end ends the pass early.
//
// Returns:
//   - error: a retention that cannot be read, or a failed statement.
func (w *Writer) pass(ctx context.Context) error {
	opCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), operationTimeout)
	defer cancel()

	retention, err := w.kept.Retention(opCtx)
	if err != nil {
		return fmt.Errorf("read the retention: %w", err)
	}

	return w.store.Maintain(ctx, w.now(), retention, func() {
		for rows := w.drain(nil, batchSize); len(rows) > 0; rows = w.drain(nil, batchSize) {
			w.report(ctx, w.writeBatch(ctx, rows))
		}
	})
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

// writeBatch writes rows in one transaction. It counts the rows a failure
// loses.
//
// Parameters:
//   - ctx: the writer's context. Its values are kept.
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
	added := map[seriesRef]seriesEntry{}

	err := s.inTx(ctx, nil, "insert samples", func(tx *sql.Tx) error {
		err := s.insertRows(ctx, tx, rows)
		if err != nil {
			return err
		}

		return s.insertReadings(ctx, tx, rows, added)
	})
	if err != nil {
		return err
	}

	s.seriesMu.Lock()
	maps.Copy(s.series, added)
	s.seriesMu.Unlock()

	return nil
}

// insertReadings inserts rows' readings within a transaction. It stores each
// series not yet stored. A reading for a series and time already stored is
// skipped.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - rows: the rows.
//   - added: receives the series stored or relabeled. They are cached once
//     the transaction commits.
//
// Returns:
//   - error: a failed statement.
func (s *Store) insertReadings(ctx context.Context, tx *sql.Tx, rows []sampleRow,
	added map[seriesRef]seriesEntry,
) error {
	statement, err := tx.PrepareContext(ctx, s.dialect.rebind(
		"INSERT INTO readings (series_id, time_ms, value) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING",
	))
	if err != nil {
		return fmt.Errorf("prepare: %w", err)
	}

	defer statement.Close()

	for i := range rows {
		for _, value := range rows[i].readings {
			id, err := s.seriesID(ctx, tx, value, added)
			if err != nil {
				return err
			}

			_, err = statement.ExecContext(ctx, id, rows[i].timeMS, value.value)
			if err != nil {
				return fmt.Errorf("insert reading: %w", err)
			}
		}
	}

	return nil
}

// seriesID returns a reading's series. It stores the series or its new label
// when the cache does not hold them.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - value: the reading.
//   - added: the series stored in this transaction. It is read first and then
//     extended.
//
// Returns:
//   - int64: the series' ID.
//   - error: a failed statement.
func (s *Store) seriesID(ctx context.Context, tx *sql.Tx, value reading,
	added map[seriesRef]seriesEntry,
) (int64, error) {
	entry, ok := added[value.ref]
	if !ok {
		s.seriesMu.Lock()

		entry, ok = s.series[value.ref]
		s.seriesMu.Unlock()
	}

	if ok && entry.label == value.label {
		return entry.id, nil
	}

	var id int64

	err := tx.QueryRowContext(ctx, s.dialect.rebind(`INSERT INTO series (server, metric, series_key, label)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (server, metric, series_key) DO UPDATE SET label = excluded.label
		RETURNING id`), value.ref.server, value.ref.metric, value.ref.key, value.label).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store series: %w", err)
	}

	added[value.ref] = seriesEntry{label: value.label, id: id}

	return id, nil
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
		policy_percent, command_percent, mode, reason, read_ok, send_ok, sent, passive, unsettled
	) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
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
			row.readOK, row.sendOK, row.sent, row.passive, row.unsettled)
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
		readings: readingsOf(server, sample),
		cpuMax:   nil, cpuAvg: nil, inlet: nil, exhaust: nil, powerWatts: nil, fanRPM: nil, controlTemp: nil,
		policyPercent: nil, commandPercent: nil,
		server: server, mode: string(sample.Mode), reason: string(sample.Command.Reason),
		timeMS: sample.Time.UnixMilli(), readOK: sample.ReadErr == nil, sendOK: sample.SendErr == nil,
		sent: sample.Sent, passive: sample.Passive, unsettled: sample.Unsettled,
	}

	if sample.ReadErr == nil {
		readings := sample.Readings
		if len(readings.CPUs) > 0 {
			row.cpuMax = new(slices.Max(readings.CPUs))
			row.cpuAvg = new(mean(readings.CPUs))
			row.controlTemp = new(sample.Decision.ControlTemp)
		}

		if readings.HasInlet {
			row.inlet = new(readings.Inlet)
		}

		if readings.HasExhaust {
			row.exhaust = new(readings.Exhaust)
		}

		if !sample.Decision.Handoff {
			row.policyPercent = new(sample.Decision.Percent)
		}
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

	if percent, manual := sample.ManualPercent(); manual {
		row.commandPercent = new(int64(percent))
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

// readingsOf returns a sample's readings. They cover every sensor and fan
// that read and the values the controller computed. They also cover the
// power and how long reading took.
//
// Parameters:
//   - server: the server's name.
//   - sample: the sample.
//
// Returns:
//   - []reading: the readings.
func readingsOf(server string, sample *control.Sample) []reading {
	readings := make([]reading, 0, len(sample.Temperatures)+len(sample.Fans)+serverReadings)
	add := func(metric Metric, key, label string, value float64) {
		readings = append(readings, reading{
			ref: seriesRef{server: server, metric: metric, key: key}, label: label, value: value,
		})
	}

	for _, temperature := range sample.Temperatures {
		metric, ok := temperatureMetrics[temperature.Role]
		if ok {
			add(metric, sensorKey(temperature.Number), temperature.Name, temperature.Celsius)
		}
	}

	for _, fan := range sample.Fans {
		add(MetricFanRPM, sensorKey(fan.Number), fan.Name, fan.RPM)
	}

	if sample.ReadErr == nil {
		if cpus := sample.Readings.CPUs; len(cpus) > 0 {
			add(MetricCPUMax, "", "", slices.Max(cpus))
			add(MetricCPUAverage, "", "", mean(cpus))
			add(MetricControlTemperature, "", "", sample.Decision.ControlTemp)
		}

		if !sample.Decision.Handoff {
			add(MetricFanPolicy, "", "", sample.Decision.Percent)
		}

		readings = optional(readings, server, MetricFanTrial, sample.Trial)
		readings = optional(readings, server, MetricAnticipation, sample.Ramp)
		readings = optional(readings, server, MetricAnticipationExpected, sample.Expected)
	}

	if sample.Power != nil {
		add(MetricPower, "", "", float64(sample.Power.Current))
	}

	if percent, manual := sample.ManualPercent(); manual {
		add(MetricFanCommand, "", "", float64(percent))
	}

	add(MetricReadDuration, "", "", sample.ReadDuration.Seconds())

	return readings
}

// optional adds a server's reading when it has a value.
//
// Parameters:
//   - readings: the readings so far.
//   - server: the server's name.
//   - metric: the reading's metric.
//   - value: its value, or nil for none.
//
// Returns:
//   - []reading: the readings.
func optional(readings []reading, server string, metric Metric, value *float64) []reading {
	if value == nil {
		return readings
	}

	return append(readings, reading{ref: seriesRef{server: server, metric: metric, key: ""}, label: "", value: *value})
}

// sensorKey returns the series key of a sensor number such as 0x0e.
//
// Parameters:
//   - number: the sensor number.
//
// Returns:
//   - string: the key.
func sensorKey(number uint8) string {
	return fmt.Sprintf("0x%02x", number)
}
