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

// bucket is the length of a summary.
const bucket = 5 * time.Minute

// Maintain rolls every finished five-minute bucket of samples and readings not
// yet summarized up into a summary. It then deletes samples, readings, and
// summaries past their retention. It also deletes sessions, logins, and
// tokens past their expiry.
//
// Parameters:
//   - ctx: cancellation.
//   - now: the current time.
//   - retention: how long samples and summaries are kept.
//
// Returns:
//   - error: a failed statement.
func (s *Store) Maintain(ctx context.Context, now time.Time, retention Retention) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}

	err = s.rollUp(ctx, tx, now)
	if err == nil {
		err = s.expire(ctx, tx, now, retention)
	}

	if err == nil {
		err = tx.Commit()
	}

	if err != nil {
		return errors.Join(fmt.Errorf("store: maintain: %w", err), tx.Rollback())
	}

	return nil
}

// rollUp summarizes the finished buckets of samples and readings after the
// newest summary and before the current, unfinished bucket. A summary already
// written is kept.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - now: the current time.
//
// Returns:
//   - error: a failed statement.
func (s *Store) rollUp(ctx context.Context, tx *sql.Tx, now time.Time) error {
	bucketMS := bucket.Milliseconds()
	current := now.UnixMilli() / bucketMS * bucketMS

	err := s.exec(ctx, tx, `INSERT INTO sample_rollups (
			server, bucket_ms, samples, cpu_max, cpu_avg, inlet, exhaust, power_watts, fan_rpm,
			command_percent, manual_ticks, failed_ticks
		)
		SELECT s.server, s.time_ms / $1 * $1 AS bucket, count(*),
			max(s.cpu_max), avg(s.cpu_avg), avg(s.inlet), avg(s.exhaust), avg(s.power_watts), avg(s.fan_rpm),
			avg(s.command_percent), count(*) FILTER (WHERE s.mode = 'manual'),
			count(*) FILTER (WHERE NOT s.read_ok OR NOT s.send_ok)
		FROM samples AS s
		WHERE s.time_ms < $2 AND s.time_ms >= coalesce(
			(SELECT max(r.bucket_ms) + $1 FROM sample_rollups AS r WHERE r.server = s.server), 0)
		GROUP BY s.server, bucket
		ON CONFLICT DO NOTHING`, bucketMS, current)
	if err != nil {
		return err
	}

	return s.exec(ctx, tx, `INSERT INTO reading_rollups (
			series_id, bucket_ms, points, min_value, avg_value, max_value
		)
		SELECT r.series_id, r.time_ms / $1 * $1 AS bucket, count(*), min(r.value), avg(r.value), max(r.value)
		FROM readings AS r
		WHERE r.time_ms < $2 AND r.time_ms >= coalesce(
			(SELECT max(u.bucket_ms) + $1 FROM reading_rollups AS u WHERE u.series_id = r.series_id), 0)
		GROUP BY r.series_id, bucket
		ON CONFLICT DO NOTHING`, bucketMS, current)
}

// expire deletes samples, readings, and summaries past their retention. It
// also deletes sessions, logins, and tokens past their expiry.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - now: the current time.
//   - retention: how long samples and summaries are kept.
//
// Returns:
//   - error: a failed statement.
func (s *Store) expire(ctx context.Context, tx *sql.Tx, now time.Time, retention Retention) error {
	for _, expired := range []struct {
		query string
		keep  time.Duration
	}{
		{"DELETE FROM samples WHERE time_ms < $1", retention.Raw},
		{"DELETE FROM readings WHERE time_ms < $1", retention.Raw},
		{"DELETE FROM sample_rollups WHERE bucket_ms < $1", retention.Rollup},
		{"DELETE FROM reading_rollups WHERE bucket_ms < $1", retention.Rollup},
		{"DELETE FROM notification_history WHERE time_ms < $1", retention.Rollup},
		{"DELETE FROM sessions WHERE expires_ms > 0 AND expires_ms <= $1", 0},
		{"DELETE FROM logins WHERE expires_ms <= $1", 0},
		{"DELETE FROM api_tokens WHERE expires_ms <= $1", 0},
	} {
		err := s.exec(ctx, tx, expired.query, now.Add(-expired.keep).UnixMilli())
		if err != nil {
			return err
		}
	}

	return nil
}
