// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/pprof"
	"sync"

	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// listeners are the daemon's plain HTTP listeners.
type listeners struct {
	// metrics serves the metrics and health checks.
	metrics net.Listener

	// profiling serves pprof, or is nil when profiling is off.
	profiling net.Listener
}

// pathProfiling is where pprof's handlers live.
const pathProfiling = "/debug/pprof/"

// openListeners binds the metrics listener. It also binds the profiling
// listener when one is configured.
//
// Parameters:
//   - ctx: cancellation for binding.
//   - cfg: the daemon's configuration.
//
// Returns:
//   - listeners: the bound listeners.
//   - error: a listener that cannot bind.
func (s *Service) openListeners(ctx context.Context, cfg *config.Serve) (listeners, error) {
	metricsListener, err := s.listen(ctx, "tcp", cfg.MetricsListen)
	if err != nil {
		return listeners{}, fmt.Errorf("listen for metrics on %s: %w", cfg.MetricsListen, err)
	}

	bound := listeners{metrics: metricsListener, profiling: nil}

	if cfg.Profiling.Listen == "" {
		return bound, nil
	}

	bound.profiling, err = s.listen(ctx, "tcp", cfg.Profiling.Listen)
	if err != nil {
		return listeners{}, errors.Join(
			fmt.Errorf("listen for profiling on %s: %w", cfg.Profiling.Listen, err), metricsListener.Close(),
		)
	}

	return bound, nil
}

// serveListeners serves the metrics and health checks. It also serves pprof
// when its listener is bound. A listener that fails stops the daemon.
//
// Parameters:
//   - ctx: the daemon's context. Its values are kept.
//   - bound: the bound listeners.
//   - routes: the metrics and health handler.
//   - stop: stops the daemon with a cause.
//
// Returns:
//   - func(): closes the listeners and returns once they have stopped. It
//     waits at most a few seconds for open requests.
func (s *Service) serveListeners(
	ctx context.Context, bound listeners, routes http.Handler, stop context.CancelCauseFunc,
) func() {
	stops := []func(){s.serveHTTP(ctx, bound.metrics, routes, stop)}

	if bound.profiling != nil {
		s.log.Warn(ctx, "Serving pprof without sign-in", keyListen, bound.profiling.Addr().String())

		stops = append(stops, s.serveHTTP(ctx, bound.profiling, profiler(), stop))
	}

	return func() {
		for _, stopOne := range stops {
			stopOne()
		}
	}
}

// serveHTTP serves a handler on a bound listener. A listener that fails stops
// the daemon.
//
// Parameters:
//   - ctx: the daemon's context. Its values are kept.
//   - listener: the bound listener.
//   - routes: the handler.
//   - stop: stops the daemon with a cause.
//
// Returns:
//   - func(): closes the listener and returns once it has stopped. It waits at
//     most a few seconds for open requests.
func (s *Service) serveHTTP(
	ctx context.Context, listener net.Listener, routes http.Handler, stop context.CancelCauseFunc,
) func() {
	server := &http.Server{Handler: routes, ReadHeaderTimeout: readHeaderTimeout}

	var done sync.WaitGroup

	done.Go(func() {
		err := server.Serve(listener)
		if !errors.Is(err, http.ErrServerClosed) {
			stop(fmt.Errorf("%w: %w", ErrListener, err))
		}
	})

	return func() {
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()

		err := server.Shutdown(shutdownCtx)
		if err != nil {
			s.log.Warn(ctx, "Closing a listener failed", keyListen, listener.Addr().String(), keyError, err)
		}

		done.Wait()
	}
}

// profiler returns pprof's handlers under [pathProfiling]. They go on a mux
// of their own. They never go on the metrics listener.
//
// Returns:
//   - [http.Handler]: the handlers.
func profiler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+pathProfiling, pprof.Index)
	mux.HandleFunc("GET "+pathProfiling+"cmdline", pprof.Cmdline)
	mux.HandleFunc("GET "+pathProfiling+"profile", pprof.Profile)
	mux.HandleFunc("GET "+pathProfiling+"symbol", pprof.Symbol)
	mux.HandleFunc("POST "+pathProfiling+"symbol", pprof.Symbol)
	mux.HandleFunc("GET "+pathProfiling+"trace", pprof.Trace)

	return mux
}
