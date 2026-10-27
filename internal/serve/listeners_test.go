// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestServeProfiling covers pprof on its own listener. It serves there and
// never on the metrics listener.
func TestServeProfiling(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	cfg.Profiling.Listen = "127.0.0.1:0"

	ctx, cancel := context.WithCancel(t.Context())
	result := fix.start(ctx, cfg)
	<-fix.address

	metricsAddress, profilingAddress := <-fix.address, <-fix.address

	code, body := get(t, profilingAddress, pathProfiling)
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "goroutine")

	code, _ = get(t, profilingAddress, pathProfiling+"cmdline")
	assert.Equal(t, http.StatusOK, code)

	code, _ = get(t, metricsAddress, pathProfiling)
	assert.Equal(t, http.StatusNotFound, code)

	cancel()
	require.NoError(t, <-result)
}

// TestServeProfilingListenFails covers a profiling listener that cannot
// start. Serve fails before any fan is touched.
func TestServeProfilingListenFails(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	cfg.Profiling.Listen = "127.0.0.1:-1"

	err := fix.service.Serve(t.Context(), &cfg)
	require.ErrorContains(t, err, "listen for profiling")
	assert.Zero(t, fix.sessions["a"].sends.Load())
}
