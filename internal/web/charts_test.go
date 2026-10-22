// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/charts"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/web/rest/mocks"
)

// record stores ticks of r730xd in the fixture's database, one a minute up
// to now.
//
// Parameters:
//   - t: the test.
//   - fix: the fixture.
//   - ticks: how many.
func record(t *testing.T, fix *fixture, ticks int) {
	t.Helper()

	writer := store.NewWriter(fix.history, discard{},
		store.Retention{Raw: 14 * 24 * time.Hour, Rollup: 400 * 24 * time.Hour})

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		writer.Run(ctx)
	}()

	for i := range ticks {
		writer.Record("r730xd", &control.Sample{
			Time: time.Now().Add(-time.Duration(ticks-i) * time.Minute), ReadDuration: time.Second,
			Mode: control.ModeAuto, Readings: control.Readings{CPUs: []float64{45}},
		})
	}

	require.NoError(t, writer.Flush(t.Context()))
	cancel()
	<-done
}

// TestReadings covers the metric picker and readings: each role sees and
// reads only what it may chart, and bad requests are refused.
func TestReadings(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	record(t, fix, 30)

	viewer := fix.bearer(t, "viewers")

	response, body := fix.do(t, http.MethodGet, "/api/v1/servers/r730xd/series", viewer)
	require.Equal(t, http.StatusOK, response.StatusCode, body)

	var catalog []charts.SeriesInfo

	decode(t, body, &catalog)

	metrics := make(map[store.Metric]int64)
	for _, info := range catalog {
		metrics[info.Metric] = info.ID
	}

	require.Contains(t, metrics, store.MetricCPUMax)
	assert.NotContains(t, metrics, store.MetricReadDuration)

	response, body = fix.do(t, http.MethodGet,
		fmt.Sprintf("/api/v1/readings?series=%d&points=10", metrics[store.MetricCPUMax]), viewer)
	require.Equal(t, http.StatusOK, response.StatusCode, body)

	var result charts.Result

	decode(t, body, &result)
	require.Len(t, result.Lines, 1)
	assert.NotEmpty(t, result.Lines[0].Buckets)
	assert.InDelta(t, 45, result.Lines[0].Buckets[0].Avg, 1e-9)

	response, body = fix.do(t, http.MethodGet, "/api/v1/servers/r730xd/series", fix.bearer(t, "admins"))
	require.Equal(t, http.StatusOK, response.StatusCode)
	decode(t, body, &catalog)

	for _, info := range catalog {
		metrics[info.Metric] = info.ID
	}

	viewer = fix.bearer(t, "viewers")

	for target, code := range map[string]int{
		fmt.Sprintf("/api/v1/readings?series=%d", metrics[store.MetricReadDuration]): http.StatusForbidden,
		"/api/v1/readings?series=999":              http.StatusNotFound,
		"/api/v1/readings?series=abc":              http.StatusBadRequest,
		"/api/v1/readings":                         http.StatusBadRequest,
		"/api/v1/readings?series=1&points=x":       http.StatusBadRequest,
		"/api/v1/readings?series=1&from=yesterday": http.StatusBadRequest,
		"/api/v1/readings?series=1&to=yesterday":   http.StatusBadRequest,
		"/api/v1/readings?series=1&from=2026-01-02T00:00:00Z&to=2026-01-01T00:00:00Z": http.StatusBadRequest,
		"/api/v1/servers/r720/series": http.StatusNotFound,
	} {
		response, body = fix.do(t, http.MethodGet, target, viewer)
		assert.Equal(t, code, response.StatusCode, "%s: %s", target, body)
	}
}

// TestReadingsFailures covers the readings endpoints when the database
// fails.
func TestReadingsFailures(t *testing.T) {
	t.Parallel()

	failing := mocks.NewMockCharts(t)
	fix := newFixture(t, func(deps *Deps) { deps.Charts = failing })
	viewer := fix.bearer(t, "viewers")

	broken := errors.New("database gone")
	failing.EXPECT().Catalog(mock.Anything, "r730xd", mock.Anything).Return(nil, broken)
	failing.EXPECT().Read(mock.Anything, mock.Anything, mock.Anything).Return(charts.Result{}, broken)

	response, _ := fix.do(t, http.MethodGet, "/api/v1/servers/r730xd/series", viewer)
	assert.Equal(t, http.StatusInternalServerError, response.StatusCode)

	response, _ = fix.do(t, http.MethodGet, "/api/v1/readings?series=1", viewer)
	assert.Equal(t, http.StatusInternalServerError, response.StatusCode)
}
