// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"fmt"
	"net/url"
	"sync"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/notify"
	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// alerts are the running notifications.
type alerts struct {
	// manager keeps the targets and where they may send.
	manager *notify.Manager

	// watch turns what happens to the servers and to gpsu into events.
	watch *notify.Watch

	// stop ends the notifications. It sends what is queued and returns once
	// done.
	stop func()
}

// silenceCheck is how often the watch looks for servers without readings.
const silenceCheck = 15 * time.Second

// startNotifications starts sending notifications. It loads the targets and
// where they may send. It watches each server for readings that stop.
// Notifications run on their own context. The last ones then still go out
// after the controllers stop.
//
// Parameters:
//   - ctx: the daemon's context. Its values are kept.
//   - cfg: the configuration.
//   - keys: seal the targets' URLs, or are nil without a key.
//   - database: keeps the targets, the policy, and the history.
//
// Returns:
//   - alerts: the running notifications.
//   - error: a failed query.
func (s *Service) startNotifications(
	ctx context.Context, cfg *config.Serve, keys *seal.Keyring, database *store.Store,
) (alerts, error) {
	policy := notify.DefaultPolicy()

	policy.AllowLoopback = s.loopback

	notifier, err := notify.New(nil, policy, s.log, database)
	if err != nil {
		return alerts{}, fmt.Errorf("notifications: %w", err)
	}

	manager := notify.NewManager(notify.ManagerConfig{
		Store: database, Audit: database, Notifier: notifier, Keys: keys, Log: s.log, Now: s.now,
	})

	err = manager.Load(ctx)
	if err != nil {
		return alerts{}, fmt.Errorf("notifications: %w", err)
	}

	watch := notify.NewWatch(notifier, linkTo(cfg))

	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))

	var running sync.WaitGroup

	running.Go(func() { notifier.Run(runCtx) })
	running.Go(func() { s.checkSilence(runCtx, watch) })

	return alerts{
		manager: manager, watch: watch,
		stop: func() {
			cancel()
			running.Wait()
		},
	}, nil
}

// checkSilence has the watch look for servers without readings until ctx
// ends.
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

// linkTo returns each server's page when gpsu serves pages.
//
// Parameters:
//   - cfg: the configuration.
//
// Returns:
//   - func(string) string: the page of a server, or "" without pages.
func linkTo(cfg *config.Serve) func(server string) string {
	if cfg.API.PublicURL == nil {
		return func(string) string { return "" }
	}

	base := cfg.API.PublicURL.String()

	return func(server string) string {
		return base + "/servers/" + url.PathEscape(server)
	}
}
