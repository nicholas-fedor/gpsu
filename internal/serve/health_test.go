// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// TestHealthStale covers when a server is ready: after its first successful
// tick, and until three intervals or 30 seconds pass without another. Failed
// ticks do not count.
func TestHealthStale(t *testing.T) {
	t.Parallel()

	now := time.Unix(0, 0)
	tracker := newHealth(func() time.Time { return now })
	tracker.watch("fast", time.Second)
	tracker.watch("slow", time.Minute)

	assert.Equal(t, []string{"fast", "slow"}, tracker.stale(), "nothing ticked yet")

	tracker.Record("fast", &control.Sample{})
	tracker.Record("slow", &control.Sample{})
	tracker.Record("slow", &control.Sample{ReadErr: errors.New("read failed")})
	assert.Empty(t, tracker.stale())

	now = now.Add(31 * time.Second)
	assert.Equal(t, []string{"fast"}, tracker.stale(), "a 1-second interval is stale after 30 seconds")

	now = now.Add(150 * time.Second)
	assert.Equal(t, []string{"fast", "slow"}, tracker.stale())
}

// TestHandlerReady covers /readyz naming the servers that are not in control.
func TestHandlerReady(t *testing.T) {
	t.Parallel()

	tracker := newHealth(time.Now)
	tracker.watch("r730xd", time.Second)

	mux := handler(prometheus.NewRegistry(), tracker)

	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, pathReady, http.NoBody))
	assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
	assert.Equal(t, "not in control: r730xd\n", recorder.Body.String())

	tracker.Record("r730xd", &control.Sample{})

	recorder = httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, pathReady, http.NoBody))
	assert.Equal(t, http.StatusOK, recorder.Code)
}
