// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"

	"github.com/nicholas-fedor/gpsu/internal/backup"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/learn"
	"github.com/nicholas-fedor/gpsu/internal/metrics"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/status"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/version"
)

// Daemon runs the controllers and the metrics listener until the context ends.
// [Service] implements it. The serve command takes the interface, so the
// command can be tested with a fake.
type Daemon interface {
	// Serve runs until ctx ends or a controller fails, and returns once every
	// controller has handed its fans back.
	//
	// Parameters:
	//   - ctx: ends the daemon.
	//   - cfg: the servers and the listener.
	//
	// Returns:
	//   - error: a failure to start, or a controller that panicked. Nil when
	//     ctx ended.
	Serve(ctx context.Context, cfg config.Serve) error
}

// Service runs controllers over lanplus sessions.
type Service struct {
	// log records what the daemon and its controllers do.
	log control.Logger

	// dial returns the session for one server's BMC.
	dial func(cfg lanplus.Config) control.Session

	// listen opens the metrics listener.
	listen func(ctx context.Context, network, address string) (net.Listener, error)

	// now returns the current time, for health checks.
	now func() time.Time
}

// recorders passes every sample to each recorder.
type recorders []control.Recorder

// monitors are what observe the controllers.
type monitors struct {
	// record receives every sample.
	record control.Recorder

	// tracker records each server's ticks for readiness and status.
	tracker *status.Tracker

	// ipmi measures each server's IPMI requests.
	ipmi *metrics.Instruments
}

// Log keys.
const (
	keyServer  = "server"
	keyServers = "servers"
	keyListen  = "listen"
	keyPanic   = "panic"
	keyError   = "error"
	keyBackup  = "backup"
	keyFrom    = "from"
	keyTo      = "to"
)

// Timeouts of the metrics listener.
const (
	// readHeaderTimeout bounds reading a request's headers.
	readHeaderTimeout = 10 * time.Second

	// shutdownTimeout bounds closing the listener when the daemon stops.
	shutdownTimeout = 5 * time.Second
)

// Daemon errors.
var (
	// ErrPanic reports a controller that panicked. Every controller stopped
	// and handed its fans back.
	ErrPanic = errors.New("serve: controller panicked")

	// ErrListener reports a metrics listener that failed while serving.
	ErrListener = errors.New("serve: metrics listener failed")
)

var (
	_ Daemon           = (*Service)(nil)
	_ control.Recorder = recorders(nil)
)

// New returns a daemon that reaches each BMC through a reconnecting lanplus
// client.
//
// Parameters:
//   - log: records what the daemon and its controllers do.
//
// Returns:
//   - *Service: the daemon.
func New(log control.Logger) *Service {
	listenConfig := &net.ListenConfig{}

	return &Service{
		log:    log,
		dial:   func(cfg lanplus.Config) control.Session { return lanplus.NewClient(cfg) },
		listen: listenConfig.Listen,
		now:    time.Now,
	}
}

// Serve runs one controller per target until ctx ends or a controller panics.
// It serves /metrics, /healthz, and /readyz. It also serves the API when it is
// configured. The history database is opened and both listeners bound before
// any controller starts. On stop, every controller hands its fans back before
// the API, the listeners, and the database close.
//
// Parameters:
//   - ctx: ends the daemon.
//   - cfg: the servers and the listener.
//
// Returns:
//   - error: a history database that cannot be opened, an invalid
//     controller configuration, a listener that cannot start, [ErrPanic], or
//     [ErrListener]. Nil when ctx ended.
func (s *Service) Serve(ctx context.Context, cfg config.Serve) error {
	registry := newRegistry()
	tracker := status.NewTracker(s.now)

	past, err := openHistory(ctx, cfg.Store, s.log, s.now, registry, s.beforeUpgrade(cfg))
	if err != nil {
		return err
	}

	defer past.close(ctx)

	book := &overrideBook{store: past.store, now: s.now, controllers: nil}
	chosen, targets := s.curves(cfg, past)

	site, err := s.openSite(ctx, cfg, past, book, tracker, chosen)
	if err != nil {
		return err
	}

	defer site.close(ctx)

	controllers, err := s.controllers(cfg.Targets, monitors{
		record:  site.recorders(recorders{metrics.New(registry), tracker, past.writer}),
		tracker: tracker, ipmi: metrics.NewInstruments(registry),
	})
	if err != nil {
		return err
	}

	book.controllers, targets.controllers = controllers, controllers

	chosen.Apply(ctx)
	book.restore(ctx, s.log)

	listener, err := s.listen(ctx, "tcp", cfg.MetricsListen)
	if err != nil {
		return fmt.Errorf("listen for metrics on %s: %w", cfg.MetricsListen, err)
	}

	past.start(ctx, len(controllers))

	runCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	stopMetrics := s.serveMetrics(ctx, listener, handler(registry, tracker), cancel)

	site.start(cancel)
	s.log.Info(ctx, "Serving", keyListen, listener.Addr().String(), keyServers, len(controllers))

	running := s.runAll(runCtx, cancel, controllers, cfg, past, s.learner(cfg, past, chosen))

	<-runCtx.Done()
	running.Wait()
	stopMetrics()

	cause := context.Cause(runCtx)
	if errors.Is(cause, ErrPanic) || errors.Is(cause, ErrListener) {
		return cause //nolint:wrapcheck // The cause is this package's own error, with its context.
	}

	return nil
}

// Record passes a sample to each recorder.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample.
func (r recorders) Record(server string, sample *control.Sample) {
	for _, recorder := range r {
		recorder.Record(server, sample)
	}
}

// backups returns the backup service.
//
// Parameters:
//   - cfg: the backups' configuration.
//   - database: the database the backups hold.
//   - caches: hold stored state in memory, which a restore drops.
//
// Returns:
//   - *backup.Service: the service.
func (s *Service) backups(cfg config.Serve, database *store.Store, caches []backup.Cache) *backup.Service {
	return backup.New(backup.Config{
		Store: database, Audit: database, Log: s.log, Now: s.now, Dir: cfg.Backups.Dir, Version: version.Version,
		Caches: caches, Keep: cfg.Backups.Keep,
	})
}

// beforeUpgrade returns the hook that backs the database up before its
// schema is upgraded. A backup that fails stops the upgrade, and gpsu does
// not start. The iDRAC keeps the fans meanwhile. A schema too old to back up
// holds nothing a backup keeps, so it is upgraded without one.
//
// Parameters:
//   - cfg: the backups' configuration.
//
// Returns:
//   - store.BeforeMigrate: the hook.
func (s *Service) beforeUpgrade(cfg config.Serve) store.BeforeMigrate {
	return func(ctx context.Context, database *store.Store, upgrade store.Upgrade) error {
		if upgrade.From < store.MinSnapshotSchema {
			s.log.Info(ctx, "Upgrading a database too old to back up", keyFrom, upgrade.From, keyTo, upgrade.To)

			return nil
		}

		made, err := s.backups(cfg, database, nil).Create(ctx, backup.KindBeforeUpgrade)
		if err != nil {
			return fmt.Errorf("back up the database: %w", err)
		}

		s.log.Info(ctx, "Backed up the database before upgrading it", keyBackup, made.ID, keyFrom, upgrade.From,
			keyTo, upgrade.To)

		return nil
	}
}

// controllers builds one controller per target, with its session measured and
// its ticks tracked.
//
// Parameters:
//   - targets: the servers.
//   - watch: what observes the controllers.
//
// Returns:
//   - map[string]*control.Controller: the controllers, by server name.
//   - error: a configuration a controller rejects.
func (s *Service) controllers(targets []config.Target, watch monitors) (map[string]*control.Controller, error) {
	controllers := make(map[string]*control.Controller, len(targets))

	for i := range targets {
		target := &targets[i]

		name := target.Control.Name
		session := watch.ipmi.Instrument(name, s.dial(target.Session))

		controller, err := control.New(&target.Control, session, s.log, watch.record)
		if err != nil {
			return nil, fmt.Errorf("server %s: %w", name, err)
		}

		controllers[name] = controller
		watch.tracker.Watch(name, target.Control.Interval)
	}

	return controllers, nil
}

// run runs one controller. A panic is recovered here once the controller has
// handed its fans back. The panic then stops every other controller, so none is
// left in manual mode by a crash.
//
// Parameters:
//   - ctx: ends the controller.
//   - cancel: stops every controller.
//   - name: the server's name.
//   - controller: the controller.
func (s *Service) run(
	ctx context.Context, cancel context.CancelCauseFunc, name string, controller *control.Controller,
) {
	defer func() {
		recovered := recover()
		if recovered == nil {
			return
		}

		s.log.Warn(ctx, "Controller panicked, stopping every controller", keyServer, name, keyPanic, recovered)
		cancel(fmt.Errorf("%w: %s: %v", ErrPanic, name, recovered))
	}()

	controller.Run(ctx)
}

// runAll starts every controller, the daily backup, and daily learning.
//
// Parameters:
//   - ctx: ends them.
//   - cancel: stops every controller.
//   - controllers: the controllers, by server name.
//   - cfg: the backups' and learning's configuration.
//   - past: the database the backups hold.
//   - learner: proposes curves for the servers that learn.
//
// Returns:
//   - *[sync.WaitGroup]: done when every one has stopped.
func (s *Service) runAll(
	ctx context.Context, cancel context.CancelCauseFunc, controllers map[string]*control.Controller, cfg config.Serve,
	past *history, learner *learn.Learner,
) *sync.WaitGroup {
	var running sync.WaitGroup

	running.Go(func() { learner.Run(ctx, cfg.Learning.Hour, cfg.Learning.Minute, time.Local) })

	for name, controller := range controllers {
		running.Go(func() { s.run(ctx, cancel, name, controller) })
	}

	if cfg.Backups.Scheduled {
		backups := s.backups(cfg, past.store, nil)

		running.Go(func() { backups.Run(ctx, cfg.Backups.Hour, cfg.Backups.Minute, time.Local) })
	}

	return &running
}

// serveMetrics serves the metrics and health checks on a bound listener. A
// listener that fails stops the daemon.
//
// Parameters:
//   - ctx: the daemon's context, whose values are kept.
//   - listener: the bound listener.
//   - routes: the metrics and health handler.
//   - stop: stops the daemon with a cause.
//
// Returns:
//   - func(): closes the listener and returns once it has stopped. It waits at
//     most a few seconds for open requests.
func (s *Service) serveMetrics(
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
			s.log.Warn(ctx, "Closing the metrics listener failed", keyError, err)
		}

		done.Wait()
	}
}

// newRegistry returns a metrics registry with the Go runtime and process
// collectors.
//
// Returns:
//   - *prometheus.Registry: the registry.
func newRegistry() *prometheus.Registry {
	registry := prometheus.NewRegistry()
	registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	return registry
}
