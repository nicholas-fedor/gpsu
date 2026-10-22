// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/status"
)

// TestHandlerReady covers /readyz naming the servers that are not in control.
func TestHandlerReady(t *testing.T) {
	t.Parallel()

	tracker := status.NewTracker(time.Now)
	tracker.Watch("r730xd", time.Second)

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
