// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"time"
)

// bucket is the length of a summary.
const bucket = 5 * time.Minute

// Maintenance statements. Each one seeks the primary key once per series or
// once per server. None scans a whole table of samples, readings, or
// summaries, so a pass stays fast as history grows. SQLite keeps the left
// table of a CROSS JOIN as the outer loop. PostgreSQL treats it as an inner
// join. A MATERIALIZED CTE gives each series or server its start as a column.
// The database then uses it to bound the key range it seeks.
var (
	// rollUpSamples summarizes each server's finished buckets after its newest
	// summary. $1 is the bucket length in milliseconds. $2 is the start of the
	// current, unfinished bucket.
	rollUpSamples = serversIn("samples") + `, starts (server, start) AS MATERIALIZED (
			SELECT v.name, coalesce(
				(SELECT max(r.bucket_ms) + $1 FROM sample_rollups AS r WHERE r.server = v.name), 0)
			FROM servers AS v WHERE v.name IS NOT NULL
		)
		INSERT INTO sample_rollups (
			server, bucket_ms, samples, cpu_max, cpu_avg, inlet, exhaust, power_watts, fan_rpm,
			command_percent, manual_ticks, failed_ticks
		)
		SELECT s.server, s.time_ms / $1 * $1 AS bucket, count(*),
			max(s.cpu_max), avg(s.cpu_avg), avg(s.inlet), avg(s.exhaust), avg(s.power_watts), avg(s.fan_rpm),
			avg(s.command_percent), count(*) FILTER (WHERE s.mode = 'manual'),
			count(*) FILTER (WHERE NOT s.read_ok OR NOT s.send_ok)
		FROM starts AS p CROSS JOIN samples AS s
		WHERE s.server = p.server AND s.time_ms >= p.start AND s.time_ms < $2
		GROUP BY s.server, bucket
		ON CONFLICT DO NOTHING`

	// rollUpReadings summarizes each series' finished buckets after its newest
	// summary. Its parameters are those of rollUpSamples.
	rollUpReadings = `WITH starts (series_id, start) AS MATERIALIZED (
			SELECT series.id, coalesce(
				(SELECT max(u.bucket_ms) + $1 FROM reading_rollups AS u WHERE u.series_id = series.id), 0)
			FROM series
		)
		INSERT INTO reading_rollups (series_id, bucket_ms, points, min_value, avg_value, max_value)
		SELECT r.series_id, r.time_ms / $1 * $1 AS bucket, count(*), min(r.value), avg(r.value), max(r.value)
		FROM starts AS p CROSS JOIN readings AS r
		WHERE r.series_id = p.series_id AND r.time_ms >= p.start AND r.time_ms < $2
		GROUP BY r.series_id, bucket
		ON CONFLICT DO NOTHING`

	// expireSamples deletes samples before $1. A server whose reads all
	// failed has samples and no series. The servers therefore come from the
	// samples themselves.
	expireSamples = serversIn("samples") +
		" DELETE FROM samples WHERE server IN (SELECT name FROM servers) AND time_ms < $1"

	// expireReadings deletes readings before $1. Every reading belongs to a
	// series.
	expireReadings = "DELETE FROM readings WHERE series_id IN (SELECT id FROM series) AND time_ms < $1"

	// expireSampleRollups deletes sample summaries before $1. A server's
	// summaries outlive its samples. The servers therefore come from the
	// summaries.
	expireSampleRollups = serversIn("sample_rollups") +
		" DELETE FROM sample_rollups WHERE server IN (SELECT name FROM servers) AND bucket_ms < $1"

	// expireReadingRollups deletes reading summaries before $1.
	expireReadingRollups = "DELETE FROM reading_rollups WHERE series_id IN (SELECT id FROM series) AND bucket_ms < $1"
)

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
	return s.inTx(ctx, nil, "maintain", func(tx *sql.Tx) error {
		err := s.rollUp(ctx, tx, now)
		if err != nil {
			return err
		}

		return s.expire(ctx, tx, now, retention)
	})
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

	err := s.exec(ctx, tx, rollUpSamples, bucketMS, current)
	if err != nil {
		return err
	}

	return s.exec(ctx, tx, rollUpReadings, bucketMS, current)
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
		{expireSamples, retention.Raw},
		{expireReadings, retention.Raw},
		{expireSampleRollups, retention.Rollup},
		{expireReadingRollups, retention.Rollup},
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

// serversIn returns a recursive CTE named servers. Its column name lists each
// server with rows in table, then NULL. Each step seeks the primary key for
// the next server. The list then costs one seek per server rather than a scan.
//
// Parameters:
//   - table: samples or sample_rollups. Each one's primary key leads with
//     server.
//
// Returns:
//   - string: the WITH clause.
func serversIn(table string) string {
	return `WITH RECURSIVE servers (name) AS (
			SELECT min(server) FROM ` + table + `
			UNION ALL
			SELECT (SELECT min(t.server) FROM ` + table + ` AS t WHERE t.server > servers.name)
			FROM servers WHERE servers.name IS NOT NULL
		)`
}
