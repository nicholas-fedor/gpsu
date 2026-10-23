// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"fmt"
	"net/url"
	"sync"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/notify"
	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/util"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// alerts are the running notifications.
type alerts struct {
	// recorder reads each tick for events. It does nothing without targets.
	recorder control.Recorder

	// sink takes events from elsewhere such as a failed backup. It does
	// nothing without targets.
	sink notify.Sink

	// manager keeps the targets set in the web UI, or is nil when the
	// configuration has no notifications block.
	manager *notify.Manager

	// watch reports servers that stop ticking, or is nil without targets.
	watch *notify.Watch

	// started says gpsu started watching some number of servers.
	started func(servers int)

	// stop says which servers failed to hand fan control back. It says gpsu
	// stopped watching some number of servers. It sends what is queued and
	// returns once done.
	stop func(released map[string]error, servers int)
}

// quiet is a recorder and sink that does nothing. A daemon without targets
// uses it.
type quiet struct{}

// silenceCheck is how often the watch looks for control loops that stopped
// ticking.
const silenceCheck = 15 * time.Second

// api returns the manager for the API. It returns nil without a
// notifications block. It never returns a nil manager inside the interface.
//
// Returns:
//   - rest.Notifications: the manager, or nil.
//
//nolint:ireturn // A missing manager must become a nil interface, not a nil pointer inside one.
func (a alerts) api() rest.Notifications {
	if a.manager == nil {
		return nil
	}

	return a.manager
}

// Notify does nothing.
//
// Parameters:
//   - event: unused.
func (quiet) Notify(notify.Event) {}

// Record does nothing.
//
// Parameters:
//   - server: unused.
//   - sample: unused.
func (quiet) Record(string, *control.Sample) {}

// startNotifications starts sending notifications when the configuration
// has a notifications block. It loads the targets set in the web UI beside
// those from the configuration file. It watches each server for a control
// loop that stops. Notifications run on their own context. The last ones
// then still go out after the controllers stop.
//
// Parameters:
//   - ctx: the daemon's context. Its values are kept.
//   - cfg: the configuration, with its secrets.
//   - keys: seal the targets set in the web UI, or are nil without a key.
//   - database: keeps the targets set in the web UI.
//
// Returns:
//   - alerts: the running notifications.
//   - error: a target that cannot be used, or a failed query.
func (s *Service) startNotifications(
	ctx context.Context, cfg *config.Serve, keys *seal.Keyring, database *store.Store,
) (alerts, error) {
	if cfg.Notifications == nil {
		return alerts{
			recorder: quiet{}, sink: quiet{}, manager: nil, watch: nil, started: func(int) {},
			stop: func(map[string]error, int) {},
		}, nil
	}

	targets := make([]notify.Target, 0, len(cfg.Notifications.Targets))
	for _, target := range cfg.Notifications.Targets {
		targets = append(targets, target.Target)
	}

	var history notify.History

	if database != nil {
		history = database
	}

	notifier, err := notify.New(targets, cfg.Notifications.Policy, s.log, history)
	if err != nil {
		return alerts{}, fmt.Errorf("notifications: %w", err)
	}

	manager, err := s.manage(ctx, keys, notifier, targets, database)
	if err != nil {
		return alerts{}, err
	}

	watch := notify.NewWatch(notifier, linkTo(cfg))

	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))

	var running sync.WaitGroup

	running.Go(func() { notifier.Run(runCtx) })
	running.Go(func() { s.checkSilence(runCtx, watch) })

	return alerts{
		recorder: watch, sink: notifier, manager: manager, watch: watch,
		started: func(servers int) {
			notifier.Notify(s.lifecycle("gpsu started", "Watching "+util.Counted(servers, "server")+"."))
		},
		stop: func(released map[string]error, servers int) {
			for name, err := range released {
				notifier.Notify(notify.NotHandedBack(name, err, s.now()))
			}

			notifier.Notify(s.lifecycle("gpsu stopped", "It stopped watching "+util.Counted(servers, "server")+"."))
			cancel()
			running.Wait()
		},
	}, nil
}

// manage keeps the targets set in the web UI beside those from the
// configuration file. It starts sending to them.
//
// Parameters:
//   - ctx: cancellation for loading.
//   - keys: seal the targets set in the web UI, or are nil without a key.
//   - notifier: sends to the targets.
//   - targets: the targets from the configuration file.
//   - database: keeps the targets set in the web UI.
//
// Returns:
//   - *notify.Manager: the manager.
//   - error: a failure to load the targets.
func (s *Service) manage(
	ctx context.Context, keys *seal.Keyring, notifier *notify.Notifier, targets []notify.Target, database *store.Store,
) (*notify.Manager, error) {
	manager := notify.NewManager(notify.ManagerConfig{
		Store: database, Audit: database, Notifier: notifier, Keys: keys, Log: s.log, Now: s.now, Static: targets,
	})

	err := manager.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("notifications: %w", err)
	}

	return manager, nil
}

// checkSilence has the watch look for stopped control loops until ctx ends.
//
// Parameters:
//   - ctx: ends the checks.
//   - watch: the watch.
func (s *Service) checkSilence(ctx context.Context, watch *notify.Watch) {
	ticker := time.NewTicker(silenceCheck)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			watch.Check(s.now())
		}
	}
}

// keyringOf derives the keys that seal secrets in the database.
//
// Parameters:
//   - keys: the key material with the current key first.
//
// Returns:
//   - *seal.Keyring: the keyring, or nil without keys.
//   - error: key material that is too short.
func keyringOf(keys []config.Secret) (*seal.Keyring, error) {
	if len(keys) == 0 {
		return nil, nil //nolint:nilnil // No key is configured, and that is not a failure.
	}

	derived := make([]*seal.Key, 0, len(keys))

	for _, material := range keys {
		key, err := seal.NewKey(material.Value)
		if err != nil {
			return nil, fmt.Errorf("seal key: %w", err)
		}

		derived = append(derived, key)
	}

	return seal.NewKeyring(derived[0], derived[1:]...), nil
}

// lifecycle describes gpsu starting or stopping.
//
// Parameters:
//   - title: the summary.
//   - message: the detail.
//
// Returns:
//   - notify.Event: the event.
func (s *Service) lifecycle(title, message string) notify.Event {
	return notify.Event{
		Time: s.now(), Server: "", Title: title, Message: message, Link: "", Severity: notify.SeverityInfo,
	}
}

// linkTo returns each server's page when gpsu serves pages.
//
// Parameters:
//   - cfg: the configuration.
//
// Returns:
//   - func(string) string: the page of a server, or "" without pages.
func linkTo(cfg *config.Serve) func(server string) string {
	if cfg.API == nil || cfg.API.PublicURL == nil {
		return func(string) string { return "" }
	}

	base := cfg.API.PublicURL.String()

	return func(server string) string {
		return base + "/servers/" + url.PathEscape(server)
	}
}
