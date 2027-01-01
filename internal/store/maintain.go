// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// SummaryLength is how much time each summary of samples or readings covers.
const SummaryLength = 5 * time.Minute

// maintainTimeout bounds one maintenance statement.
const maintainTimeout = time.Minute

// idracRan is true for a sample taken while the iDRAC ran the fans. In passive
// mode it always does. The mode is then only what gpsu would have done. An
// unknown mode doesn't count, since nobody is known to run the fans. Neither
// does a command that failed after a good read. It may have taken the fans from
// the iDRAC. After a failed read, gpsu only asks for iDRAC auto. A failure then
// leaves the iDRAC its fans.
const idracRan = "passive OR (mode = '" + string(control.ModeAuto) + "' AND (send_ok OR NOT read_ok))"

// Maintenance statements. Each one covers one server or one series, which is
// $1. Both databases then seek the primary key straight to the rows that are
// due. A statement that joined every series to its readings would leave the
// choice to the database. PostgreSQL would read the whole history.
const (
	// rollUpSamples summarizes a server's buckets after its newest summary. $2
	// is the bucket length in milliseconds. $3 is the end of the last bucket.
	rollUpSamples = `INSERT INTO sample_rollups (
			server, bucket_ms, samples, cpu_max, cpu_avg, inlet, exhaust, power_watts, fan_rpm,
			command_percent, manual_ticks, failed_ticks, idrac_ticks
		)
		SELECT server, time_ms / $2 * $2 AS bucket, count(*),
			max(cpu_max), avg(cpu_avg), avg(inlet), avg(exhaust), avg(power_watts), avg(fan_rpm),
			avg(command_percent), count(*) FILTER (WHERE mode = 'manual'),
			count(*) FILTER (WHERE NOT read_ok OR NOT send_ok),
			count(*) FILTER (WHERE ` + idracRan + `)
		FROM samples
		WHERE server = $1 AND time_ms < $3 AND time_ms >= (
			SELECT coalesce(max(bucket_ms) + $2, 0) FROM sample_rollups WHERE server = $1
		)
		GROUP BY server, bucket
		ON CONFLICT DO NOTHING`

	// rollUpReadings summarizes a series' buckets after its newest summary. Its
	// other parameters are those of rollUpSamples.
	rollUpReadings = `INSERT INTO reading_rollups (series_id, bucket_ms, points, min_value, avg_value, max_value)
		SELECT series_id, time_ms / $2 * $2 AS bucket, count(*), min(value), avg(value), max(value)
		FROM readings
		WHERE series_id = $1 AND time_ms < $3 AND time_ms >= (
			SELECT coalesce(max(bucket_ms) + $2, 0) FROM reading_rollups WHERE series_id = $1
		)
		GROUP BY series_id, bucket
		ON CONFLICT DO NOTHING`

	// expireSamples deletes a server's samples before $2.
	expireSamples = "DELETE FROM samples WHERE server = $1 AND time_ms < $2"

	// expireReadings deletes a series' readings before $2.
	expireReadings = "DELETE FROM readings WHERE series_id = $1 AND time_ms < $2"

	// expireSampleRollups deletes a server's sample summaries before $2.
	expireSampleRollups = "DELETE FROM sample_rollups WHERE server = $1 AND bucket_ms < $2"

	// expireReadingRollups deletes a series' reading summaries before $2.
	expireReadingRollups = "DELETE FROM reading_rollups WHERE series_id = $1 AND bucket_ms < $2"
)

// listSeries lists every series. Every reading and its summaries belong to
// one.
const listSeries = "SELECT id FROM series"

// Maintain rolls samples and readings up into five-minute summaries. A bucket
// is summarized once it ended at least five minutes ago. Maintain then deletes
// samples, readings, and summaries past their retention. It also deletes
// sessions, logins, and tokens past their expiry. A pass takes as long as it
// needs. Each statement has up to one minute. A pass that fails or is canceled
// keeps what it finished. The next one does the rest.
//
// Parameters:
//   - ctx: cancellation.
//   - now: the current time.
//   - retention: how long samples and summaries are kept.
//   - between: runs before each statement. It may use the store.
//
// Returns:
//   - error: a failed statement.
func (s *Store) Maintain(ctx context.Context, now time.Time, retention Retention, between func()) error {
	// Each statement commits on its own. Deleting a long history then never
	// starts over. Nothing is deleted before every summary is written.
	err := s.rollUp(ctx, now, between)
	if err == nil {
		err = s.expire(ctx, now, retention, between)
	}

	if err != nil {
		return fmt.Errorf("store: maintain: %w", err)
	}

	return nil
}

// rollUp summarizes the buckets of samples and readings after the newest
// summary. It leaves out a bucket that ended less than five minutes ago. A
// summary already written is kept.
//
// Parameters:
//   - ctx: cancellation.
//   - now: the current time.
//   - between: runs before each statement.
//
// Returns:
//   - error: a failed statement.
func (s *Store) rollUp(ctx context.Context, now time.Time, between func()) error {
	// A tick is stored under the time it began. It can reach the store after
	// its bucket has ended. A summary written by then would leave it out.
	bucketMS := SummaryLength.Milliseconds()
	end := now.Add(-SummaryLength).UnixMilli() / bucketMS * bucketMS

	err := s.execEach(ctx, between, listServers("samples"), rollUpSamples, bucketMS, end)
	if err != nil {
		return err
	}

	return s.execEach(ctx, between, listSeries, rollUpReadings, bucketMS, end)
}

// expire deletes samples, readings, and summaries past their retention. It
// also deletes sessions, logins, and tokens past their expiry.
//
// Parameters:
//   - ctx: cancellation.
//   - now: the current time.
//   - retention: how long samples and summaries are kept.
//   - between: runs before each statement.
//
// Returns:
//   - error: a failed statement.
func (s *Store) expire(ctx context.Context, now time.Time, retention Retention, between func()) error {
	// A server whose reads all failed has samples and no series. Its summaries
	// outlive its samples. Each table therefore lists its own servers.
	for _, expired := range []struct {
		keys  string
		query string
		keep  time.Duration
	}{
		{listServers("samples"), expireSamples, retention.Raw},
		{listSeries, expireReadings, retention.Raw},
		{listServers("sample_rollups"), expireSampleRollups, retention.Rollup},
		{listSeries, expireReadingRollups, retention.Rollup},
	} {
		err := s.execEach(ctx, between, expired.keys, expired.query, now.Add(-expired.keep).UnixMilli())
		if err != nil {
			return err
		}
	}

	for _, expired := range []struct {
		query string
		keep  time.Duration
	}{
		{"DELETE FROM notification_history WHERE time_ms < $1", retention.Rollup},
		{"DELETE FROM sessions WHERE expires_ms > 0 AND expires_ms <= $1", 0},
		{"DELETE FROM logins WHERE expires_ms <= $1", 0},
		{"DELETE FROM api_tokens WHERE expires_ms <= $1", 0},
	} {
		err := bounded(ctx, between, func(ctx context.Context) error {
			return s.exec(ctx, s.db, expired.query, now.Add(-expired.keep).UnixMilli())
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// execEach runs a statement once for each server or series.
//
// Parameters:
//   - ctx: cancellation.
//   - between: runs before each statement.
//   - keys: the query that lists them.
//   - query: the statement. Its $1 is the server or series.
//   - args: its other arguments from $2 on.
//
// Returns:
//   - error: a failed query or statement.
func (s *Store) execEach(ctx context.Context, between func(), keys, query string, args ...any) error {
	var listed []any

	err := bounded(ctx, between, func(ctx context.Context) error {
		return readRows(ctx, s.db, keys, func(row *sql.Rows) error {
			var key any

			err := row.Scan(&key)
			if err != nil {
				return fmt.Errorf("key: %w", err)
			}

			listed = append(listed, key)

			return nil
		})
	})
	if err != nil {
		return err
	}

	for _, key := range listed {
		err = bounded(ctx, between, func(ctx context.Context) error {
			return s.exec(ctx, s.db, query, append([]any{key}, args...)...)
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// bounded runs one maintenance statement for up to one minute.
//
// Parameters:
//   - ctx: cancellation.
//   - between: runs first. Its time does not count.
//   - statement: runs the statement.
//
// Returns:
//   - error: the statement's error.
func bounded(ctx context.Context, between func(), statement func(ctx context.Context) error) error {
	between()

	ctx, cancel := context.WithTimeout(ctx, maintainTimeout)
	defer cancel()

	return statement(ctx)
}

// listServers returns a query for each server with rows in a table. Each step
// seeks the primary key for the next server. The query then costs one seek
// per server rather than a scan.
//
// Parameters:
//   - table: samples or sample_rollups. Each one's primary key leads with
//     server.
//
// Returns:
//   - string: the query.
func listServers(table string) string {
	return `WITH RECURSIVE servers (name) AS (
			SELECT min(server) FROM ` + table + `
			UNION ALL
			SELECT (SELECT min(server) FROM ` + table + ` WHERE server > servers.name)
			FROM servers WHERE servers.name IS NOT NULL
		)
		SELECT name FROM servers WHERE name IS NOT NULL`
}
