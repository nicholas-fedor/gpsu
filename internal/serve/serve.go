// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"

	"github.com/nicholas-fedor/gpsu/internal/backup"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/fleet"
	"github.com/nicholas-fedor/gpsu/internal/forecast"
	"github.com/nicholas-fedor/gpsu/internal/inventory"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/learn"
	"github.com/nicholas-fedor/gpsu/internal/metrics"
	"github.com/nicholas-fedor/gpsu/internal/notify"
	"github.com/nicholas-fedor/gpsu/internal/revisions"
	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/status"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/version"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
)

// Daemon runs the controllers and the metrics listener until the context ends.
// [Service] implements it. The serve command takes the interface. Its tests
// then use a fake.
type Daemon interface {
	// Serve runs until ctx ends or a controller fails. It returns once every
	// controller has handed its fans back.
	//
	// Parameters:
	//   - ctx: ends the daemon.
	//   - cfg: the servers and the listener.
	//
	// Returns:
	//   - error: a failure to start or a controller that panicked. Nil when
	//     ctx ended.
	Serve(ctx context.Context, cfg *config.Serve) error
}

// Logger records what the daemon, its controllers, and their BMC sessions
// do.
type Logger interface {
	control.Logger
	lanplus.Logger
}

// Service runs controllers over lanplus sessions.
type Service struct {
	// log records what the daemon, its controllers, and their sessions do.
	log Logger

	// dial returns the session for one server's BMC.
	dial func(cfg lanplus.Config) control.Session

	// listen opens the metrics listener.
	listen func(ctx context.Context, network, address string) (net.Listener, error)

	// now returns the current time for health checks.
	now func() time.Time

	// loopback lets notification targets reach the loopback address. Only
	// tests set it.
	loopback bool
}

// recorders passes every sample to each recorder.
type recorders []control.Recorder

// serverState is what the daemon keeps for the servers it runs.
type serverState struct {
	// running answers lookups through the fleet.
	running *roster

	// stock keeps the servers in the database.
	stock *inventory.Service

	// book keeps the overrides and applies them to the controllers.
	book *overrideBook

	// handoffs keeps the handoffs that are due over a restart.
	handoffs *handoffBook

	// chosen runs each server's chosen curve.
	chosen *revisions.Service

	// tracker records each server's ticks for the Status page.
	tracker *status.Tracker

	// learner proposes curves for the servers that learn. It keeps the
	// learning settings.
	learner *learn.Learner

	// forecasts find the load each anticipating server expects.
	forecasts *forecast.Service

	// keys encrypt the secrets gpsu keeps in its database, or are nil
	// without a seal key.
	keys *seal.Keyring

	// secrets reads keys in Vault, or is nil without Vault.
	secrets inventory.Secrets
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
//   - log: records what the daemon, its controllers, and their sessions do.
//
// Returns:
//   - *Service: the daemon.
func New(log Logger) *Service {
	listenConfig := &net.ListenConfig{}

	return &Service{
		log:      log,
		dial:     func(cfg lanplus.Config) control.Session { return lanplus.NewClient(cfg, log) },
		listen:   listenConfig.Listen,
		now:      time.Now,
		loopback: false,
	}
}

// Serve runs one controller per server in the database until ctx ends or a
// controller panics. It serves /metrics, /healthz, and /readyz. It also
// serves the API when it is configured. Secrets in Vault are read first. The
// database is opened and both listeners bound before any controller starts. On stop, every
// controller hands its fans back before the API, the listeners, and the
// database close.
//
// Parameters:
//   - ctx: ends the daemon.
//   - cfg: the servers and the listener. Its secrets in Vault are filled in.
//
// Returns:
//   - error: a secret that cannot be read, a seal key that cannot be used, a
//     history database that cannot be opened, a listener that cannot start,
//     [ErrPanic], or [ErrListener]. Nil when ctx ended.
func (s *Service) Serve(ctx context.Context, cfg *config.Serve) error {
	client, closeSecrets, err := s.openSecrets(ctx, cfg)
	if err != nil {
		return err
	}

	defer closeSecrets()

	keys, err := keyringOf(cfg.Seal)
	if err != nil {
		return err
	}

	var secrets inventory.Secrets

	if client != nil {
		secrets = client
	}

	return s.runDaemon(ctx, cfg, keys, secrets)
}

// backups returns the backup service.
//
// Parameters:
//   - cfg: the backups' configuration.
//   - database: the database the backups hold.
//   - plans: keeps when the daily backup runs and how many backups stay.
//   - caches: hold stored state in memory. A restore drops it.
//   - failed: hears of a scheduled backup that failed, or is nil.
//
// Returns:
//   - *backup.Service: the service.
func (s *Service) backups(
	cfg *config.Serve, database *store.Store, plans *backup.Planner, caches []backup.Cache, failed func(error),
) *backup.Service {
	return backup.New(backup.Config{
		Store: database, Audit: database, Log: s.log, Now: s.now, Dir: cfg.Backups.Dir, Version: version.Version,
		Plans: plans, Caches: caches, Failed: failed,
	})
}

// beforeUpgrade returns the hook that backs the database up before its
// schema is upgraded. A backup that fails stops the upgrade. Then gpsu does
// not start. The iDRAC keeps the fans meanwhile.
//
// Parameters:
//   - cfg: the backups' configuration.
//
// Returns:
//   - store.BeforeMigrate: the hook.
func (s *Service) beforeUpgrade(cfg *config.Serve) store.BeforeMigrate {
	return func(ctx context.Context, database *store.Store, upgrade store.Upgrade) error {
		plans := backup.NewPlanner(backup.PlannerConfig{Store: database, Audit: database, Log: s.log, Now: s.now})

		made, err := s.backups(cfg, database, plans, nil, nil).Create(ctx, backup.KindBeforeUpgrade)
		if err != nil {
			return fmt.Errorf("back up the database: %w", err)
		}

		s.log.Info(ctx, "Backed up the database before upgrading it", keyBackup, made.ID, keyFrom, upgrade.From,
			keyTo, upgrade.To)

		return nil
	}
}

// fleetOf gives the roster the fleet that runs every server's controller.
// The roster then answers before the first server joins. Each server's session
// is measured. Each controller's samples reach the recorders and the server's
// metrics. A panic stops the daemon.
//
// Parameters:
//   - ctx: carries values for logging a panic.
//   - stop: stops the daemon with a cause.
//   - registry: holds the metrics.
//   - held: what is kept for each server. Its roster gets the fleet.
//   - hub: the live state of the API, or nil without an API.
//   - watch: reports servers that stop ticking, or is nil without
//     notifications.
//   - record: the other recorders.
func (s *Service) fleetOf(
	ctx context.Context, stop context.CancelCauseFunc, registry *prometheus.Registry, held *serverState,
	hub *live.Hub, watch *notify.Watch, record recorders,
) {
	meters, ipmi := metrics.New(registry), metrics.NewInstruments(registry)
	observer := &members{
		serverState: held, ctx: ctx, log: s.log, now: s.now, watch: watch, meters: meters, ipmi: ipmi, hub: hub,
	}

	held.running.fleet = fleet.New(fleet.Config{
		Connect: func(spec *fleet.Spec) control.Session {
			return ipmi.Instrument(spec.Control.Name, s.dial(spec.Session))
		},
		Log: s.log, Recorder: append(recorders{meters}, record...), Observers: []fleet.Observer{observer},
		Panicked: func(err error) {
			s.log.Warn(ctx, "Controller panicked, stopping every controller", keyPanic, err)
			stop(fmt.Errorf("%w: %w", ErrPanic, err))
		},
	})
}

// runAll runs the fleet, the daily backup, daily learning, and the hourly
// forecasts.
//
// Parameters:
//   - ctx: ends them.
//   - servers: the fleet.
//   - cfg: the backups' configuration.
//   - past: the database the backups hold.
//   - learner: proposes curves for the servers that learn.
//   - forecasts: find the load each anticipating server expects.
//   - notifications: hear of a scheduled backup that failed.
//
// Returns:
//   - *[sync.WaitGroup]: done when every one has stopped.
func (s *Service) runAll(
	ctx context.Context, servers *fleet.Fleet, cfg *config.Serve, past *history, learner *learn.Learner,
	forecasts *forecast.Service, notifications alerts,
) *sync.WaitGroup {
	var running sync.WaitGroup

	running.Go(func() { learner.Run(ctx, time.Local) })
	running.Go(func() { forecasts.Run(ctx) })
	running.Go(func() { servers.Run(ctx) })

	backups := s.backups(cfg, past.store, past.plans, nil, func(err error) {
		notifications.watch.BackupFailed(err, s.now())
	})

	running.Go(func() { backups.Run(ctx, time.Local) })

	return &running
}

// runDaemon runs the daemon once its secrets are read. It opens the database,
// the API, and the listeners. Then it runs every server's controller until
// ctx ends.
//
// Parameters:
//   - ctx: ends the daemon.
//   - cfg: the configuration with its secrets.
//   - keys: seal secrets in the database, or are nil without a key.
//   - secrets: reads servers' passwords from Vault, or is nil without Vault.
//
// Returns:
//   - error: as for [Service.Serve].
func (s *Service) runDaemon(
	ctx context.Context, cfg *config.Serve, keys *seal.Keyring, secrets inventory.Secrets,
) error {
	registry := newRegistry()

	past, err := openHistory(ctx, cfg.Store, s.log, s.now, registry, s.beforeUpgrade(cfg))
	if err != nil {
		return err
	}

	defer past.close(ctx)

	notifications, err := s.startNotifications(ctx, cfg, keys, past.store)
	if err != nil {
		return err
	}

	defer notifications.stop()

	held := s.serversOf(cfg, past, keys, secrets)

	site, err := s.openSite(ctx, cfg, past, notifications.manager, held)
	if err != nil {
		return err
	}

	defer site.close(ctx)

	runCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	s.fleetOf(ctx, cancel, registry, held, site.live(), notifications.watch,
		site.recorders(recorders{held.tracker, past.writer, notifications.watch}))

	err = held.load(ctx)
	if err != nil {
		return err
	}

	bound, err := s.openListeners(ctx, cfg)
	if err != nil {
		return err
	}

	// This forgets each handoff whose server gpsu controls again. It therefore
	// comes after every step that can still keep the controllers from running.
	held.handoffs.resume(ctx)
	past.start(ctx, len(held.running.Names()))
	notifications.watch.Started(s.now())

	stopListeners := s.serveListeners(ctx, bound, handler(registry, held.tracker), cancel)

	site.start(cancel)
	s.log.Info(ctx, "Serving", keyListen, bound.metrics.Addr().String(), keyServers, len(held.running.Names()))

	running := s.runAll(runCtx, held.running.fleet, cfg, past, held.learner, held.forecasts, notifications)

	<-runCtx.Done()
	running.Wait()
	stopListeners()
	notifications.watch.Stopped(held.running.fleet.Released(), s.now())

	return stopCause(runCtx)
}

// serversOf returns what the daemon keeps for its servers. The roster has
// no fleet yet. The inventory changes the fleet through it.
//
// Parameters:
//   - cfg: the configuration.
//   - past: the database.
//   - keys: seal the servers' passwords, or are nil without a key.
//   - secrets: reads servers' passwords from Vault, or is nil without Vault.
//
// Returns:
//   - *serverState: what the daemon keeps.
func (s *Service) serversOf(
	cfg *config.Serve, past *history, keys *seal.Keyring, secrets inventory.Secrets,
) *serverState {
	running := &roster{fleet: nil}
	chosen := s.curves(past, running)

	return &serverState{
		running: running,
		stock: inventory.New(inventory.Config{
			Store: past.store, Fleet: running, Keys: keys, Secrets: secrets, Log: s.log, Now: s.now,
			Passive: cfg.Passive,
		}),
		book:     &overrideBook{store: past.store, now: s.now, servers: running},
		handoffs: &handoffBook{store: past.store, log: s.log, servers: running, waiting: nil},
		chosen:   chosen,
		tracker:  status.NewTracker(s.now),
		learner: learn.New(learn.Config{
			Ticks: past.store, Curves: chosen, Log: s.log, Now: s.now, Servers: running, Store: past.store,
		}),
		forecasts: forecast.New(forecast.Config{
			History: powerHistory{store: past.store}, Servers: running, Log: s.log, Now: s.now,
		}),
		keys: keys, secrets: secrets,
	}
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

// load adds the stored servers to the fleet and reads the handoffs left from the
// last run. gpsu doesn't start without either. Fans could otherwise stay at a
// speed without anyone knowing.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: a failed query.
func (h *serverState) load(ctx context.Context) error {
	err := h.stock.Load(ctx)
	if err != nil {
		return err //nolint:wrapcheck // The inventory's error names the inventory.
	}

	return h.handoffs.load(ctx)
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

// stopCause returns why the daemon stopped when that is a failure.
//
// Parameters:
//   - runCtx: the daemon's run context. It has ended.
//
// Returns:
//   - error: [ErrPanic] or [ErrListener] with its context, or nil when the
//     daemon was asked to stop.
func stopCause(runCtx context.Context) error {
	cause := context.Cause(runCtx)
	if errors.Is(cause, ErrPanic) || errors.Is(cause, ErrListener) {
		return cause //nolint:wrapcheck // The cause is this package's own error, with its context.
	}

	return nil
}
