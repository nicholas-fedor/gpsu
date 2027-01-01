// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Point is one point of a server's history. It is a tick's sample or a
// five-minute summary of them. A nil value was not read.
type Point struct {
	// Time is the tick's time, or the start of the summary's bucket.
	Time time.Time

	// CPUMax is the hottest CPU in degrees Celsius.
	CPUMax *float64

	// CPUAvg is the CPUs' average in degrees Celsius.
	CPUAvg *float64

	// Inlet is the inlet temperature in degrees Celsius.
	Inlet *float64

	// Exhaust is the exhaust temperature in degrees Celsius.
	Exhaust *float64

	// PowerWatts is the system power.
	PowerWatts *float64

	// FanRPM is the fans' average speed.
	FanRPM *float64

	// CommandPercent is the fan speed gpsu set while it controlled the fans.
	CommandPercent *float64

	// Samples is how many ticks the point covers.
	Samples int

	// ManualTicks is how many of them gpsu controlled the fans.
	ManualTicks int

	// FailedTicks is how many of them failed to read or send.
	FailedTicks int
}

// Span selects a server's history between two times. Its points come oldest
// first.
type Span struct {
	// From is the first time included.
	From time.Time

	// To is the first time excluded.
	To time.Time

	// Server is the server's name.
	Server string

	// Limit is the most points returned.
	Limit int
}

// ControlBucket counts a server's ticks over one step of a [Window]. It tells
// how much of that time the iDRAC ran the fans.
type ControlBucket struct {
	// Time is the start of the bucket.
	Time time.Time

	// Ticks is how many ticks the bucket holds.
	Ticks int

	// IDRACTicks is how many of them the iDRAC ran the fans for. It runs them
	// for every tick of a server in passive mode.
	IDRACTicks int
}

// Rollups returns a server's five-minute summaries in a span.
//
// Parameters:
//   - ctx: cancellation.
//   - span: the server, times, and limit.
//
// Returns:
//   - []Point: the summaries sorted oldest first.
//   - error: a failed query.
func (s *Store) Rollups(ctx context.Context, span Span) ([]Point, error) {
	return s.points(ctx, `SELECT bucket_ms, cpu_max, cpu_avg, inlet, exhaust, power_watts, fan_rpm,
			command_percent, samples, manual_ticks, failed_ticks
		FROM sample_rollups WHERE server = $1 AND bucket_ms >= $2 AND bucket_ms < $3
		ORDER BY bucket_ms LIMIT $4`, span)
}

// Samples returns a server's ticks in a span. Each is a point of one sample.
//
// Parameters:
//   - ctx: cancellation.
//   - span: the server, times, and limit.
//
// Returns:
//   - []Point: the samples sorted oldest first.
//   - error: a failed query.
func (s *Store) Samples(ctx context.Context, span Span) ([]Point, error) {
	return s.points(ctx, `SELECT time_ms, cpu_max, cpu_avg, inlet, exhaust, power_watts, fan_rpm,
			command_percent, 1,
			CASE WHEN mode = 'manual' THEN 1 ELSE 0 END,
			CASE WHEN read_ok AND send_ok THEN 0 ELSE 1 END
		FROM samples WHERE server = $1 AND time_ms >= $2 AND time_ms < $3
		ORDER BY time_ms LIMIT $4`, span)
}

// SampleControl counts how many of a server's ticks the iDRAC ran the fans for
// in a window.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server's name.
//   - window: the times and step.
//
// Returns:
//   - []ControlBucket: the buckets that hold ticks. They come oldest first.
//   - error: a failed query.
func (s *Store) SampleControl(ctx context.Context, server string, window Window) ([]ControlBucket, error) {
	return s.controlBuckets(ctx, `SELECT time_ms / $2 * $2 AS bucket, count(*), count(*) FILTER (WHERE `+idracRan+`)
		FROM samples WHERE server = $1 AND time_ms >= $3 AND time_ms < $4
		GROUP BY bucket ORDER BY bucket`, window.args(server))
}

// RollupControl counts as [Store.SampleControl] does, from the five-minute
// summaries. It also covers the ticks newer than the newest summary. A step
// shorter than five minutes yields one bucket per summary.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server's name.
//   - window: the times and step.
//
// Returns:
//   - []ControlBucket: the buckets that hold ticks. They come oldest first.
//   - error: a failed query.
func (s *Store) RollupControl(ctx context.Context, server string, window Window) ([]ControlBucket, error) {
	// The samples get one lower bound for the reason given in RollupBuckets.
	return s.controlBuckets(ctx, `WITH rolled AS (
			SELECT max(bucket_ms) + $5 AS until_ms FROM sample_rollups WHERE server = $1
		)
		SELECT bucket, sum(ticks), sum(idrac) FROM (
			SELECT bucket_ms / $2 * $2 AS bucket, samples AS ticks, idrac_ticks AS idrac
			FROM sample_rollups WHERE server = $1 AND bucket_ms >= $3 AND bucket_ms < $4
			UNION ALL
			SELECT time_ms / $2 * $2, 1, CASE WHEN `+idracRan+` THEN 1 ELSE 0 END
			FROM samples WHERE server = $1 AND time_ms < $4
				AND time_ms >= (SELECT CASE WHEN until_ms > $3 THEN until_ms ELSE $3 END FROM rolled)
		) AS parts
		GROUP BY bucket ORDER BY bucket`, window.args(server, SummaryLength.Milliseconds()))
}

// controlBuckets runs a query for a server's ticks and reads its buckets.
//
// Parameters:
//   - ctx: cancellation.
//   - query: a query that selects a bucket's start, its ticks, and the ticks
//     the iDRAC ran the fans for.
//   - args: the query's arguments.
//
// Returns:
//   - []ControlBucket: the buckets.
//   - error: a failed query.
func (s *Store) controlBuckets(ctx context.Context, query string, args []any) ([]ControlBucket, error) {
	buckets := []ControlBucket{}

	err := readRows(ctx, s.db, s.dialect.rebind(query), func(row *sql.Rows) error {
		var (
			bucket ControlBucket
			timeMS int64
		)

		err := row.Scan(&timeMS, &bucket.Ticks, &bucket.IDRACTicks)
		if err != nil {
			return fmt.Errorf("bucket: %w", err)
		}

		bucket.Time = time.UnixMilli(timeMS)
		buckets = append(buckets, bucket)

		return nil
	}, args...)
	if err != nil {
		return nil, fmt.Errorf("store: read fan control: %w", err)
	}

	return buckets, nil
}

// points runs a history query and reads its points.
//
// Parameters:
//   - ctx: cancellation.
//   - query: a query that selects a point's columns in Point's order.
//   - span: the server, times, and limit.
//
// Returns:
//   - []Point: the points.
//   - error: a failed query.
func (s *Store) points(ctx context.Context, query string, span Span) ([]Point, error) {
	rows, err := s.db.QueryContext(ctx, s.dialect.rebind(query),
		span.Server, span.From.UnixMilli(), span.To.UnixMilli(), span.Limit)
	if err != nil {
		return nil, fmt.Errorf("store: query history: %w", err)
	}

	defer rows.Close()

	points := []Point{}

	for rows.Next() {
		var (
			point  Point
			timeMS int64
			values [7]sql.NullFloat64
		)

		err = rows.Scan(&timeMS, &values[0], &values[1], &values[2], &values[3], &values[4], &values[5],
			&values[6], &point.Samples, &point.ManualTicks, &point.FailedTicks)
		if err != nil {
			return nil, fmt.Errorf("store: read history: %w", err)
		}

		point.Time = time.UnixMilli(timeMS)

		for i, target := range []**float64{
			&point.CPUMax, &point.CPUAvg, &point.Inlet, &point.Exhaust, &point.PowerWatts, &point.FanRPM,
			&point.CommandPercent,
		} {
			if values[i].Valid {
				*target = new(values[i].Float64)
			}
		}

		points = append(points, point)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: read history: %w", err)
	}

	return points, nil
}
