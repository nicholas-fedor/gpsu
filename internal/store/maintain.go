// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// bucket is the length of a summary.
const bucket = 5 * time.Minute

// Maintain rolls every finished five-minute bucket not yet summarized up into
// a summary, then deletes samples and summaries past their retention.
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

	bucketMS := bucket.Milliseconds()
	current := now.UnixMilli() / bucketMS * bucketMS

	// Buckets after the newest summary and before the current, unfinished
	// bucket. INSERT OR IGNORE keeps a summary already written.
	_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO sample_rollups (
			server, bucket_ms, samples, cpu_max, cpu_avg, inlet, exhaust, power_watts, fan_rpm,
			command_percent, manual_ticks, failed_ticks
		)
		SELECT s.server, s.time_ms / ?1 * ?1 AS bucket_ms, count(*),
			max(s.cpu_max), avg(s.cpu_avg), avg(s.inlet), avg(s.exhaust), avg(s.power_watts), avg(s.fan_rpm),
			avg(s.command_percent), sum(s.mode = 'manual'), sum(NOT s.read_ok OR NOT s.send_ok)
		FROM samples AS s
		WHERE s.time_ms < ?2 AND s.time_ms >= coalesce(
			(SELECT max(r.bucket_ms) + ?1 FROM sample_rollups AS r WHERE r.server = s.server), 0)
		GROUP BY s.server, bucket_ms`, bucketMS, current)
	if err == nil {
		_, err = tx.ExecContext(ctx, "DELETE FROM samples WHERE time_ms < ?",
			now.Add(-retention.Raw).UnixMilli())
	}

	if err == nil {
		_, err = tx.ExecContext(ctx, "DELETE FROM sample_rollups WHERE bucket_ms < ?",
			now.Add(-retention.Rollup).UnixMilli())
	}

	if err == nil {
		err = tx.Commit()
	}

	if err != nil {
		return errors.Join(fmt.Errorf("store: maintain: %w", err), tx.Rollback())
	}

	return nil
}
