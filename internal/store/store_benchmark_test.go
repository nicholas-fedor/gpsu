// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// BenchmarkBuckets measures reading one series of a chart from a day of
// readings 5 s apart. A server's history chart reads five series each time it
// is drawn. The hour and six-hour charts read raw readings in 18 s and 108 s
// steps. The day charts read five-minute summaries. A full-width one has
// 5-minute steps and a half-width one 10-minute steps.
func BenchmarkBuckets(b *testing.B) {
	store, err := Open(b.Context(), DriverSQLite, filepath.Join(b.TempDir(), "gpsu.db"))
	if err != nil {
		b.Fatal(err)
	}

	b.Cleanup(func() { _ = store.Close() })

	const (
		interval = 5 * time.Second
		day      = 24 * time.Hour
		batch    = 1000
	)

	end := time.UnixMilli(0).Add(2 * day)
	rows := make([]sampleRow, 0, batch)

	for at := end.Add(-day); at.Before(end); at = at.Add(interval) {
		rows = append(rows, rowOf("r730xd", sensorSample(at.UnixMilli(), 40+float64(at.Unix()%20))))
		if len(rows) == batch {
			err = store.insertSamples(b.Context(), rows)
			if err != nil {
				b.Fatal(err)
			}

			rows = rows[:0]
		}
	}

	err = store.insertSamples(b.Context(), rows)
	if err == nil {
		err = store.Maintain(b.Context(), end, Retention{Raw: 2 * day, Rollup: 7 * day}, idle)
	}

	if err != nil {
		b.Fatal(err)
	}

	list, err := store.ListSeries(b.Context(), "r730xd")
	if err != nil {
		b.Fatal(err)
	}

	var cpu int64

	for _, series := range list {
		if series.Metric == MetricCPUMax {
			cpu = series.ID
		}
	}

	for _, chart := range []struct {
		read func(ctx context.Context, id int64, window Window) ([]Bucket, error)
		name string
		span time.Duration
		step time.Duration
	}{
		{name: "hour", span: time.Hour, step: 18 * time.Second, read: store.ReadingBuckets},
		{name: "six-hours", span: 6 * time.Hour, step: 108 * time.Second, read: store.ReadingBuckets},
		{name: "full-width-day", span: day, step: 5 * time.Minute, read: store.RollupBuckets},
		{name: "half-width-day", span: day, step: 10 * time.Minute, read: store.RollupBuckets},
	} {
		b.Run(chart.name, func(b *testing.B) {
			window := Window{From: end.Add(-chart.span), To: end, Step: chart.step}

			b.ReportAllocs()

			for b.Loop() {
				_, err := chart.read(b.Context(), cpu, window)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkMaintain measures an hourly maintenance pass over two weeks of one
// server's history. Readings come every 5 s for 20 series. Summaries stop an
// hour before the end, as they do between passes. The cost of a pass should
// not grow with the history it keeps.
func BenchmarkMaintain(b *testing.B) {
	store, err := Open(b.Context(), DriverSQLite, filepath.Join(b.TempDir(), "gpsu.db"))
	if err != nil {
		b.Fatal(err)
	}

	b.Cleanup(func() { _ = store.Close() })

	const (
		interval = 5 * time.Second
		history  = 14 * 24 * time.Hour
		series   = 20
	)

	ticks := int64(history / interval)
	step := interval.Milliseconds()
	end := time.UnixMilli(ticks * step)
	summarized := end.Add(-time.Hour).UnixMilli() / SummaryLength.Milliseconds() * SummaryLength.Milliseconds()

	for _, query := range []string{
		`WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < $1)
		INSERT INTO series (id, server, metric, series_key, label)
		SELECT i, 'r730xd', 'metric', 'key' || i, 'label' FROM n`,
		`WITH RECURSIVE n (i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM n WHERE i < $2 - 1)
		INSERT INTO samples (server, time_ms, mode, reason, read_ok, send_ok, sent, passive)
		SELECT 'r730xd', i * $3, 'manual', '', 1, 1, 1, 0 FROM n`,
		`WITH RECURSIVE n (i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM n WHERE i < $2 - 1)
		INSERT INTO readings (series_id, time_ms, value)
		SELECT series.id, n.i * $3, 40 FROM series CROSS JOIN n`,
		`INSERT INTO sample_rollups (server, bucket_ms, samples, manual_ticks, failed_ticks)
		SELECT server, time_ms, 60, 60, 0 FROM samples WHERE time_ms % $4 = 0 AND time_ms < $5`,
		`INSERT INTO reading_rollups (series_id, bucket_ms, points, min_value, avg_value, max_value)
		SELECT series_id, time_ms, 60, 40, 40, 40 FROM readings WHERE time_ms % $4 = 0 AND time_ms < $5`,
	} {
		_, err = store.db.ExecContext(b.Context(), store.dialect.rebind(query),
			series, ticks, step, SummaryLength.Milliseconds(), summarized)
		if err != nil {
			b.Fatal(err)
		}
	}

	retention := Retention{Raw: history, Rollup: 400 * 24 * time.Hour}

	for b.Loop() {
		err = store.Maintain(b.Context(), end, retention, idle)
		if err != nil {
			b.Fatal(err)
		}
	}
}
