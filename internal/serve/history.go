// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/nicholas-fedor/gpsu/internal/backup"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/retention"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// history keeps the database for the daemon's lifetime. That holds the
// samples, the audit log, how long they stay, and the backup plan.
type history struct {
	// log records failures.
	log control.Logger

	// now returns the current time for audit events.
	now func() time.Time

	// store is the database.
	store *store.Store

	// writer stores the samples.
	writer *store.Writer

	// plans keeps when the daily backup runs and how many backups stay.
	plans *backup.Planner

	// kept keeps how long the history stays.
	kept *retention.Service

	// stop ends the writer.
	stop context.CancelFunc

	// done waits for the writer.
	done sync.WaitGroup

	// started reports that start ran. Only then does close record the stop.
	started bool
}

// auditTimeout bounds writing one audit event.
const auditTimeout = 5 * time.Second

// openHistory opens and migrates the database. It also registers the
// writer's counters.
//
// Parameters:
//   - ctx: cancellation for opening and migrating.
//   - settings: the database settings.
//   - log: records failures.
//   - now: returns the current time.
//   - registerer: where to register the counters.
//   - before: runs before the database's schema is upgraded, or nil.
//
// Returns:
//   - *history: the history. It is not yet writing.
//   - error: a database that cannot be opened or migrated, or a failure in
//     before.
func openHistory(
	ctx context.Context, settings config.Store, log control.Logger, now func() time.Time,
	registerer prometheus.Registerer, before store.BeforeMigrate,
) (*history, error) {
	source := settings.Path
	if settings.Driver == store.DriverPostgres {
		source = string(settings.URI)
	}

	database, err := store.OpenWith(ctx, settings.Driver, source, before)
	if err != nil {
		return nil, fmt.Errorf("open history: %w", err)
	}

	kept := retention.New(retention.Config{Store: database, Log: log, Now: now})
	writer := store.NewWriter(database, log, kept)

	registerer.MustRegister(
		prometheus.NewCounterFunc(prometheus.CounterOpts{
			Namespace: "gpsu", Subsystem: "store", Name: "dropped_samples_total", Unit: "",
			Help:        "Samples not stored because the write queue was full.",
			ConstLabels: nil,
		}, func() float64 { return float64(writer.Dropped()) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{
			Namespace: "gpsu", Subsystem: "store", Name: "failed_samples_total", Unit: "",
			Help:        "Samples lost to a failed write.",
			ConstLabels: nil,
		}, func() float64 { return float64(writer.Failed()) }),
	)

	return &history{
		log: log, now: now, store: database, writer: writer, kept: kept,
		plans: backup.NewPlanner(backup.PlannerConfig{Store: database, Audit: database, Log: log, Now: now}),
		stop:  func() {}, done: sync.WaitGroup{}, started: false,
	}, nil
}

// audit records a daemon event. It logs a failure to record it.
//
// Parameters:
//   - ctx: the daemon's context. Its values are kept.
//   - action: what happened.
//   - detail: context for it.
func (h *history) audit(ctx context.Context, action, detail string) {
	auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), auditTimeout)
	defer cancel()

	err := h.store.Audit(auditCtx, store.Event{
		Time: h.now(), ID: 0, Actor: store.ActorDaemon, Action: action, Server: "", Detail: detail,
	})
	if err != nil {
		h.log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}
}

// close stops the writer once it has written the queue. It records the stop if
// the start was recorded. Then it closes the database. Call it only after
// every controller has stopped.
//
// Parameters:
//   - ctx: the daemon's context. Its values are kept.
func (h *history) close(ctx context.Context) {
	h.stop()
	h.done.Wait()

	if h.started {
		h.audit(ctx, store.ActionStop, "")
	}

	err := h.store.Close()
	if err != nil {
		h.log.Warn(ctx, "Closing the history failed", keyError, err)
	}
}

// start runs the writer and records the start.
//
// Parameters:
//   - ctx: the daemon's context. Its values are kept. The writer runs until
//     close.
//   - servers: how many servers are controlled.
func (h *history) start(ctx context.Context, servers int) {
	writerCtx, stop := context.WithCancel(context.WithoutCancel(ctx))

	h.stop = stop

	h.done.Go(func() { h.writer.Run(writerCtx) })
	h.audit(ctx, store.ActionStart, util.Counted(servers, "server"))

	h.started = true
}
