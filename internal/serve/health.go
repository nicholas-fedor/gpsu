// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/nicholas-fedor/gpsu/internal/metrics"
	"github.com/nicholas-fedor/gpsu/internal/status"
)

// Health check paths.
const (
	// pathMetrics serves the metrics.
	pathMetrics = "/metrics"

	// pathHealth reports that the process serves requests.
	pathHealth = "/healthz"

	// pathReady reports that every controller is in control.
	pathReady = "/readyz"
)

// handler serves the metrics and health checks.
//
// Parameters:
//   - gatherer: the metrics.
//   - tracker: the controllers' ticks.
//
// Returns:
//   - [http.Handler]: the handler.
func handler(gatherer prometheus.Gatherer, tracker *status.Tracker) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET "+pathMetrics, metrics.Handler(gatherer))
	mux.HandleFunc("GET "+pathHealth, func(writer http.ResponseWriter, _ *http.Request) {
		writeStatus(writer, http.StatusOK, "ok")
	})
	mux.HandleFunc("GET "+pathReady, func(writer http.ResponseWriter, _ *http.Request) {
		stale := tracker.Stale()
		if len(stale) > 0 {
			writeStatus(writer, http.StatusServiceUnavailable, "not in control: "+strings.Join(stale, ", "))

			return
		}

		writeStatus(writer, http.StatusOK, "ok")
	})

	return mux
}

// writeStatus writes a plain-text status line.
//
// Parameters:
//   - writer: the response.
//   - code: the HTTP status code.
//   - body: the line, without its newline.
func writeStatus(writer http.ResponseWriter, code int, body string) {
	writer.Header().Set("Content-Type", "text/plain; charset=utf-8")
	writer.WriteHeader(code)

	_, _ = fmt.Fprintln(writer, body)
}
