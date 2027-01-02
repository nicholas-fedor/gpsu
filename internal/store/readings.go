// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Metric names a kind of reading as it is stored.
type Metric string

// Series is one chartable series. It is one sensor or fan of a server. It can
// also be a value the controller computed for the whole server.
type Series struct {
	// Server is the server's name.
	Server string

	// Metric is what the series measures.
	Metric Metric

	// Key tells a metric's series apart. It can be a sensor number. It is ""
	// for a value of the whole server.
	Key string

	// Label is the sensor's name, or "" for a value of the whole server.
	Label string

	// ID identifies the series.
	ID int64
}

// Bucket summarizes a series' readings over one step of a [Window].
type Bucket struct {
	// Time is the start of the bucket.
	Time time.Time

	// Min is the lowest reading.
	Min float64

	// Avg is the average reading.
	Avg float64

	// Max is the highest reading.
	Max float64

	// Count is how many readings the bucket holds.
	Count int
}

// Window selects readings between two times. It groups them into buckets of a
// step.
type Window struct {
	// From is the first time included.
	From time.Time

	// To is the first time excluded.
	To time.Time

	// Step is the length of each bucket. It is at least a millisecond.
	Step time.Duration
}

// Metrics gpsu stores.
const (
	// MetricCPUTemperature is a processor sensor in degrees Celsius.
	MetricCPUTemperature Metric = "cpu_temperature"

	// MetricInletTemperature is the inlet sensor in degrees Celsius.
	MetricInletTemperature Metric = "inlet_temperature"

	// MetricExhaustTemperature is the exhaust sensor in degrees Celsius.
	MetricExhaustTemperature Metric = "exhaust_temperature"

	// MetricFanRPM is one fan's speed in revolutions per minute.
	MetricFanRPM Metric = "fan_rpm"

	// MetricControlTemperature is the temperature in degrees Celsius that the
	// policy decided on.
	MetricControlTemperature Metric = "control_temperature"

	// MetricCPUMax is the hottest processor in degrees Celsius.
	MetricCPUMax Metric = "cpu_max_temperature"

	// MetricCPUAverage is the processors' average in degrees Celsius.
	MetricCPUAverage Metric = "cpu_average_temperature"

	// MetricFanCommand is the fan speed in percent that gpsu set while it
	// controlled the fans.
	MetricFanCommand Metric = "fan_command_percent"

	// MetricFanPolicy is the policy's fan speed in percent before the
	// governor's limits. It includes anticipation's ramp.
	MetricFanPolicy Metric = "fan_policy_percent"

	// MetricFanTrial is the policy's fan speed in percent with every
	// running trial applied, as if each ran.
	MetricFanTrial Metric = "fan_trial_percent"

	// MetricAnticipation is how many points anticipation added to the
	// policy's fan speed.
	MetricAnticipation Metric = "anticipation_percent"

	// MetricAnticipationExpected is how many points anticipation would add
	// for expected load, whether it added them or not.
	MetricAnticipationExpected Metric = "anticipation_expected_percent"

	// MetricPower is the system power in watts.
	MetricPower Metric = "power_watts"

	// MetricReadDuration is how long reading the sensors took in seconds.
	MetricReadDuration Metric = "read_duration_seconds"
)

// ListSeries returns a server's series.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server's name.
//
// Returns:
//   - []Series: the series sorted by metric and key.
//   - error: a failed query.
func (s *Store) ListSeries(ctx context.Context, server string) ([]Series, error) {
	rows, err := s.db.QueryContext(ctx, s.dialect.rebind(`SELECT id, server, metric, series_key, label
		FROM series WHERE server = $1 ORDER BY metric, series_key`), server)
	if err != nil {
		return nil, fmt.Errorf("store: query series: %w", err)
	}

	defer rows.Close()

	list := []Series{}

	for rows.Next() {
		var series Series

		err = rows.Scan(&series.ID, &series.Server, &series.Metric, &series.Key, &series.Label)
		if err != nil {
			return nil, fmt.Errorf("store: read series: %w", err)
		}

		list = append(list, series)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: read series: %w", err)
	}

	return list, nil
}

// ReadingBuckets summarizes a series' readings in a window.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the series.
//   - window: the times and step.
//
// Returns:
//   - []Bucket: the buckets that hold readings. They come oldest first.
//   - error: a failed query.
func (s *Store) ReadingBuckets(ctx context.Context, id int64, window Window) ([]Bucket, error) {
	return s.buckets(ctx, `SELECT time_ms / $2 * $2 AS bucket, count(*), min(value), avg(value), max(value)
		FROM readings WHERE series_id = $1 AND time_ms >= $3 AND time_ms < $4
		GROUP BY bucket ORDER BY bucket`, id, window)
}

// RollupBuckets summarizes a series' five-minute summaries in a window. It
// also covers the series' readings newer than its newest summary. Maintenance
// has not rolled those up yet. A step shorter than five minutes yields one
// bucket per summary.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the series.
//   - window: the times and step.
//
// Returns:
//   - []Bucket: the buckets that hold summaries or readings. They come oldest
//     first.
//   - error: a failed query.
func (s *Store) RollupBuckets(ctx context.Context, id int64, window Window) ([]Bucket, error) {
	// The readings get one lower bound, the later of the window's start and the
	// newest summary's end. Given both, SQLite would seek by the window's start
	// and read every reading in it.
	return s.buckets(ctx, `WITH rolled AS (
			SELECT max(bucket_ms) + $5 AS until_ms FROM reading_rollups WHERE series_id = $1
		)
		SELECT bucket, sum(points), min(low), sum(mean * points) / sum(points), max(high) FROM (
			SELECT bucket_ms / $2 * $2 AS bucket, points, min_value AS low, avg_value AS mean, max_value AS high
			FROM reading_rollups WHERE series_id = $1 AND bucket_ms >= $3 AND bucket_ms < $4
			UNION ALL
			SELECT time_ms / $2 * $2, 1, value, value, value
			FROM readings WHERE series_id = $1 AND time_ms < $4
				AND time_ms >= (SELECT CASE WHEN until_ms > $3 THEN until_ms ELSE $3 END FROM rolled)
		) AS parts
		GROUP BY bucket ORDER BY bucket`, id, window, SummaryLength.Milliseconds())
}

// GetSeries returns one series.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the series.
//
// Returns:
//   - Series: the series.
//   - error: [ErrNotFound], or a failed query.
func (s *Store) GetSeries(ctx context.Context, id int64) (Series, error) {
	var series Series

	err := s.db.QueryRowContext(ctx, s.dialect.rebind(`SELECT id, server, metric, series_key, label
		FROM series WHERE id = $1`), id).Scan(&series.ID, &series.Server, &series.Metric, &series.Key, &series.Label)
	if errors.Is(err, sql.ErrNoRows) {
		return Series{}, ErrNotFound
	}

	if err != nil {
		return Series{}, fmt.Errorf("store: read series: %w", err)
	}

	return series, nil
}

// buckets runs a bucket query and reads its buckets.
//
// Parameters:
//   - ctx: cancellation.
//   - query: a query that selects a bucket's start, count, min, average, and
//     max.
//   - id: the series.
//   - window: the times and step.
//   - extra: the query's arguments after the window's.
//
// Returns:
//   - []Bucket: the buckets.
//   - error: a failed query.
func (s *Store) buckets(ctx context.Context, query string, id int64, window Window, extra ...any) ([]Bucket, error) {
	rows, err := s.db.QueryContext(ctx, s.dialect.rebind(query), window.args(id, extra...)...)
	if err != nil {
		return nil, fmt.Errorf("store: query readings: %w", err)
	}

	defer rows.Close()

	buckets := []Bucket{}

	for rows.Next() {
		var (
			bucket Bucket
			timeMS int64
		)

		err = rows.Scan(&timeMS, &bucket.Count, &bucket.Min, &bucket.Avg, &bucket.Max)
		if err != nil {
			return nil, fmt.Errorf("store: read readings: %w", err)
		}

		bucket.Time = time.UnixMilli(timeMS)
		buckets = append(buckets, bucket)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: read readings: %w", err)
	}

	return buckets, nil
}

// args returns the arguments of a query that groups rows into the window's
// buckets.
//
// Parameters:
//   - key: the series or server. It is $1.
//   - extra: the arguments after the window's. They start at $5.
//
// Returns:
//   - []any: the key, the step, the start, the end, and the extra arguments.
//     Times are in milliseconds.
func (w Window) args(key any, extra ...any) []any {
	step := max(w.Step.Milliseconds(), 1)

	return append([]any{key, step, w.From.UnixMilli(), w.To.UnixMilli()}, extra...)
}
