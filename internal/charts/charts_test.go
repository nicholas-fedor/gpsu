// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package charts

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// discard drops log messages.
type discard struct{}

// kept is a retention that never changes.
type kept store.Retention

// lost is a retention that cannot be read.
type lost struct{}

// Debug discards a message.
func (discard) Debug(context.Context, string, ...any) {}

// Info discards a message.
func (discard) Info(context.Context, string, ...any) {}

// Warn discards a message.
func (discard) Warn(context.Context, string, ...any) {}

// Retention returns the retention.
//
// Returns:
//   - [store.Retention]: the retention.
//   - error: nil.
func (k kept) Retention(context.Context) (store.Retention, error) {
	return store.Retention(k), nil
}

// Retention fails.
//
// Returns:
//   - [store.Retention]: the zero retention.
//   - error: a failure.
func (lost) Retention(context.Context) (store.Retention, error) {
	return store.Retention{}, errors.New("database gone")
}

// now is the fixed current time of the tests.
var now = time.Date(2026, time.October, 21, 12, 0, 0, 0, time.UTC)

// newService returns a service over a store holding a week of readings. The
// readings come one tick every ten minutes. The hottest processor reads 40 °C
// plus the hours since the week began.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *Service: the service.
func newService(t *testing.T) *Service {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	writer := store.NewWriter(database, discard{}, kept{Raw: 100 * 365 * 24 * time.Hour, Rollup: 100 * 365 * 24 * time.Hour})

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		writer.Run(ctx)
	}()

	start := now.Add(-7 * 24 * time.Hour)
	for tick := start; tick.Before(now); tick = tick.Add(10 * time.Minute) {
		cpu := 40 + tick.Sub(start).Hours()
		writer.Record("r730xd", &control.Sample{
			Time: tick, ReadDuration: 200 * time.Millisecond, Mode: control.ModeAuto,
			Readings:     control.Readings{CPUs: []float64{cpu}},
			Temperatures: []control.Temperature{{Name: "Temp", Role: control.RoleCPU, Celsius: cpu, Number: 0x0e}},
		})

		if tick.Minute() == 0 && tick.Hour()%6 == 0 {
			require.NoError(t, writer.Flush(t.Context()))
		}
	}

	require.NoError(t, writer.Flush(t.Context()))
	cancel()
	<-done

	return New(Config{
		Store:     database,
		Access:    access.New(access.Config{Store: database, Now: func() time.Time { return now }, Log: discard{}}),
		Now:       func() time.Time { return now },
		Retention: kept{Raw: 14 * 24 * time.Hour, Rollup: 400 * 24 * time.Hour},
	})
}

// seriesID returns the ID of a catalog's series.
//
// Parameters:
//   - t: the test.
//   - catalog: the series.
//   - metric: the series' metric.
//
// Returns:
//   - int64: the ID.
func seriesID(t *testing.T, catalog []SeriesInfo, metric store.Metric) int64 {
	t.Helper()

	for _, info := range catalog {
		if info.Metric == metric {
			return info.ID
		}
	}

	require.Failf(t, "series not found", "%s", metric)

	return 0
}

// TestCatalog covers the metric picker's series. Each has its unit and
// category. Connection health appears only for roles that may see it.
func TestCatalog(t *testing.T) {
	t.Parallel()

	service := newService(t)

	admin, err := service.Catalog(t.Context(), "r730xd", access.DefaultPolicy(auth.RoleAdmin))
	require.NoError(t, err)

	viewer, err := service.Catalog(t.Context(), "r730xd", access.DefaultPolicy(auth.RoleViewer))
	require.NoError(t, err)

	assert.Len(t, viewer, len(admin)-1, "viewers do not see the read time")

	for _, info := range admin {
		assert.NotEmpty(t, info.Unit, "%+v", info.Metric)
		assert.NotEmpty(t, info.Category, "%+v", info.Metric)
	}

	cpu := seriesID(t, admin, store.MetricCPUTemperature)
	for _, info := range admin {
		if info.ID == cpu {
			assert.Equal(t, SeriesInfo{
				Server: "r730xd", Metric: store.MetricCPUTemperature, Key: "0x0e", Label: "Temp",
				Unit: UnitCelsius, Category: CategoryTemperatures, ID: cpu,
			}, info)
		}
	}

	none, err := service.Catalog(t.Context(), "r720", access.DefaultPolicy(auth.RoleAdmin))
	require.NoError(t, err)
	assert.Empty(t, none)
}

// TestReadRawAndSummarized covers the step and source. A short range reads
// raw readings. A day at the default points reads five-minute summaries. So
// does a week, in whole summaries.
// So does a short range past the readings kept. A retention that cannot be
// read is an error.
func TestReadRawAndSummarized(t *testing.T) {
	t.Parallel()

	service := newService(t)
	admin := access.DefaultPolicy(auth.RoleAdmin)

	catalog, err := service.Catalog(t.Context(), "r730xd", admin)
	require.NoError(t, err)

	cpu := seriesID(t, catalog, store.MetricCPUMax)

	hour, err := service.Read(t.Context(), admin, Query{From: now.Add(-time.Hour), To: now, IDs: []int64{cpu}, Points: 0})
	require.NoError(t, err)
	assert.False(t, hour.Summarized)
	assert.InDelta(t, 12, hour.StepSeconds, 0)
	require.Len(t, hour.Lines, 1)
	assert.Len(t, hour.Lines[0].Buckets, 6, "six ticks in the hour")

	day, err := service.Read(t.Context(), admin, Query{From: time.Time{}, To: time.Time{}, IDs: []int64{cpu}, Points: 0})
	require.NoError(t, err)
	assert.True(t, day.Summarized)
	assert.InDelta(t, 300, day.StepSeconds, 0)
	require.Len(t, day.Lines[0].Buckets, 144, "a tick every ten minutes")
	assert.True(t, now.Add(-10*time.Minute).Equal(day.Lines[0].Buckets[143].Time), "the newest reading has no summary yet")

	week, err := service.Read(t.Context(), admin, Query{
		From: now.Add(-7 * 24 * time.Hour), To: time.Time{}, IDs: []int64{cpu}, Points: 168,
	})
	require.NoError(t, err)
	assert.True(t, week.Summarized)
	assert.InDelta(t, time.Hour.Seconds(), week.StepSeconds, 0)
	require.Len(t, week.Lines[0].Buckets, 168)

	first := week.Lines[0].Buckets[0]
	assert.Equal(t, 6, first.Count)
	assert.InDelta(t, 40, first.Min, 1e-9)
	assert.InDelta(t, 40+50.0/60, first.Max, 1e-9)

	hourQuery := Query{From: now.Add(-time.Hour), To: now, IDs: []int64{cpu}, Points: 0}

	service.cfg.Retention = kept{Raw: 30 * time.Minute, Rollup: 400 * 24 * time.Hour}
	hour, err = service.Read(t.Context(), admin, hourQuery)
	require.NoError(t, err)
	assert.True(t, hour.Summarized, "readings past the retention come from the summaries")

	service.cfg.Retention = lost{}
	_, err = service.Read(t.Context(), admin, hourQuery)
	require.Error(t, err)
}

// TestStep covers the time each point of a chart covers. A step just short of
// five minutes becomes five. A longer one is rounded up to whole summaries. A
// shorter one stays as it is, down to a second. So does the step of a range
// shorter than five minutes.
func TestStep(t *testing.T) {
	t.Parallel()

	const day = 24 * time.Hour

	for name, tt := range map[string]struct {
		span   time.Duration
		points int
		want   time.Duration
	}{
		"empty range":      {span: 0, points: 300, want: time.Second},
		"part of a second": {span: 10 * time.Minute, points: 400, want: time.Second},
		"just too short":   {span: 538 * time.Second, points: 2, want: 269 * time.Second},
		"just long enough": {span: 540 * time.Second, points: 2, want: 5 * time.Minute},
		"short range":      {span: 280 * time.Second, points: 1, want: 280 * time.Second},
		"full-width day":   {span: day, points: 300, want: 5 * time.Minute},
		"whole summary":    {span: 5 * time.Minute, points: 1, want: 5 * time.Minute},
		"half-width day":   {span: day, points: 150, want: 10 * time.Minute},
		"full-width week":  {span: 7 * day, points: 300, want: 35 * time.Minute},
	} {
		assert.Equal(t, tt.want, Step(tt.span, tt.points), name)
	}
}

// TestReadLimits covers what a role may read. The range is cut to its
// limit. A series it may not chart is refused. The series count is bounded.
func TestReadLimits(t *testing.T) {
	t.Parallel()

	service := newService(t)
	viewer := access.DefaultPolicy(auth.RoleViewer)

	catalog, err := service.Catalog(t.Context(), "r730xd", access.DefaultPolicy(auth.RoleAdmin))
	require.NoError(t, err)

	cpu, read := seriesID(t, catalog, store.MetricCPUMax), seriesID(t, catalog, store.MetricReadDuration)
	week := now.Add(-7 * 24 * time.Hour)

	result, err := service.Read(t.Context(), viewer, Query{From: week, To: now, IDs: []int64{cpu}, Points: 24})
	require.NoError(t, err)
	assert.Equal(t, now.Add(-24*time.Hour), result.From)

	old, err := service.Read(t.Context(), viewer, Query{From: week, To: week.Add(time.Hour), IDs: []int64{cpu}})
	require.NoError(t, err)
	assert.Equal(t, old.To, old.From, "a range wholly before the limit is empty")
	assert.Empty(t, old.Lines[0].Buckets)

	_, err = service.Read(t.Context(), viewer, Query{IDs: []int64{read}})
	require.ErrorIs(t, err, ErrForbidden)

	_, err = service.Read(t.Context(), viewer, Query{IDs: []int64{-1}})
	require.ErrorIs(t, err, ErrNotFound)

	for name, query := range map[string]Query{
		"no series":       {IDs: nil},
		"too many":        {IDs: make([]int64, access.DefaultLimits().SeriesPerChart+1)},
		"too many points": {IDs: []int64{cpu}, Points: maxPoints + 1},
		"backwards":       {From: now, To: now.Add(-time.Hour), IDs: []int64{cpu}},
	} {
		_, err = service.Read(t.Context(), viewer, query)
		require.ErrorIs(t, err, ErrInvalid, name)
	}

	_, err = service.Read(t.Context(), access.DefaultPolicy(auth.RoleAdmin), Query{IDs: make([]int64, 9)})
	require.ErrorIs(t, err, ErrNotFound, "admins may ask for more series than the limit")
}

// TestControl covers how much of each point's time the iDRAC ran the fans. Its
// points are those a chart of the same query reads, from raw readings and from
// summaries. A role that may not see who controls the fans is refused. So is a
// query that makes no sense.
func TestControl(t *testing.T) {
	t.Parallel()

	service := newService(t)
	admin := access.DefaultPolicy(auth.RoleAdmin)

	catalog, err := service.Catalog(t.Context(), "r730xd", admin)
	require.NoError(t, err)

	cpu := seriesID(t, catalog, store.MetricCPUMax)

	for name, query := range map[string]Query{
		"raw":        {From: now.Add(-time.Hour), To: now, IDs: []int64{cpu}, Points: 0},
		"summarized": {From: now.Add(-7 * 24 * time.Hour), To: now, IDs: []int64{cpu}, Points: 168},
	} {
		read, readErr := service.Read(t.Context(), admin, query)
		require.NoError(t, readErr, name)

		buckets, controlErr := service.Control(t.Context(), admin, "r730xd", query)
		require.NoError(t, controlErr, name)
		require.Len(t, buckets, len(read.Lines[0].Buckets), name)

		for i, bucket := range buckets {
			assert.Equal(t, store.ControlBucket{
				Time: read.Lines[0].Buckets[i].Time, Ticks: read.Lines[0].Buckets[i].Count,
				IDRACTicks: read.Lines[0].Buckets[i].Count,
			}, bucket, name)
		}
	}

	_, err = service.Control(t.Context(), admin, "r730xd", Query{From: now, To: now.Add(-time.Hour), IDs: nil, Points: 0})
	require.ErrorIs(t, err, ErrInvalid)

	blind := access.DefaultPolicy(auth.RoleViewer)
	delete(blind.Grants, access.ChartControl)

	_, err = service.Control(t.Context(), blind, "r730xd", Query{From: time.Time{}, To: time.Time{}, IDs: nil, Points: 0})
	require.ErrorIs(t, err, ErrForbidden)
}
