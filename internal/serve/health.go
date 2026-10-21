// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/metrics"
)

// health tracks whether each controller is in control.
type health struct {
	// now returns the current time.
	now func() time.Time

	// staleAfter is how long each server may go without a successful tick.
	staleAfter map[string]time.Duration

	// lastSuccess is each server's last successful tick.
	lastSuccess map[string]time.Time

	// mu guards the maps.
	mu sync.Mutex
}

// Health check paths and limits.
const (
	// pathMetrics serves the metrics.
	pathMetrics = "/metrics"

	// pathHealth reports that the process serves requests.
	pathHealth = "/healthz"

	// pathReady reports that every controller is in control.
	pathReady = "/readyz"

	// staleTicks is how many intervals a server may go without a successful
	// tick before it is not ready.
	staleTicks = 3

	// minStale is the shortest a server may go without a successful tick
	// before it is not ready, so a short interval tolerates one slow
	// reconnect.
	minStale = 30 * time.Second
)

var _ control.Recorder = (*health)(nil)

// newHealth returns a tracker that watches no server yet.
//
// Parameters:
//   - now: returns the current time.
//
// Returns:
//   - *health: the tracker.
func newHealth(now func() time.Time) *health {
	return &health{
		now:         now,
		staleAfter:  make(map[string]time.Duration),
		lastSuccess: make(map[string]time.Time),
		mu:          sync.Mutex{},
	}
}

// Record notes a tick that read the sensors and sent any due command.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample.
func (h *health) Record(server string, sample *control.Sample) {
	if sample.ReadErr != nil || sample.SendErr != nil {
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	h.lastSuccess[server] = h.now()
}

// stale returns the servers without a recent successful tick.
//
// Returns:
//   - []string: the servers, sorted.
func (h *health) stale() []string {
	h.mu.Lock()
	defer h.mu.Unlock()

	now := h.now()

	var stale []string

	for server, after := range h.staleAfter {
		last, ok := h.lastSuccess[server]
		if !ok || now.Sub(last) > after {
			stale = append(stale, server)
		}
	}

	slices.Sort(stale)

	return stale
}

// watch adds a server, which is not ready until its first successful tick.
//
// Parameters:
//   - server: the server's name.
//   - interval: its tick interval.
func (h *health) watch(server string, interval time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.staleAfter[server] = max(staleTicks*interval, minStale)
}

// handler serves the metrics and health checks.
//
// Parameters:
//   - gatherer: the metrics.
//   - health: the controllers' health.
//
// Returns:
//   - [http.Handler]: the handler.
func handler(gatherer prometheus.Gatherer, health *health) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET "+pathMetrics, metrics.Handler(gatherer))
	mux.HandleFunc("GET "+pathHealth, func(writer http.ResponseWriter, _ *http.Request) {
		writeStatus(writer, http.StatusOK, "ok")
	})
	mux.HandleFunc("GET "+pathReady, func(writer http.ResponseWriter, _ *http.Request) {
		stale := health.stale()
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
