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
// steps. The day chart reads five-minute summaries in 10-minute steps.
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
		err = store.Maintain(b.Context(), end, Retention{Raw: 2 * day, Rollup: 7 * day})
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
		{name: "day", span: day, step: 10 * time.Minute, read: store.RollupBuckets},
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
