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
