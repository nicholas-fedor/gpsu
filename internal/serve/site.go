// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"fmt"
	"net"
	"sync"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/backup"
	"github.com/nicholas-fedor/gpsu/internal/charts"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/factors"
	"github.com/nicholas-fedor/gpsu/internal/overrides"
	"github.com/nicholas-fedor/gpsu/internal/owner"
	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/status"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/theme"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/version"
	"github.com/nicholas-fedor/gpsu/internal/web"
	"github.com/nicholas-fedor/gpsu/internal/web/authn"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// signInParts are the services that sign users in.
type signInParts struct {
	// local signs users in to local accounts.
	local *accounts.Service

	// owners sets up gpsu's owner.
	owners *owner.Service

	// limits keeps the limits on signing in.
	limits *signin.Service

	// factors keeps the second factors of local accounts.
	factors *factors.Service
}

// site is the API for the daemon's lifetime. A nil *site is no API. Every
// method on it does nothing.
type site struct {
	// log records failures.
	log control.Logger

	// app serves the API.
	app *web.App

	// hub is the servers' live state. Servers join it as the fleet adds
	// them.
	hub *live.Hub

	// listener is the API's bound listener.
	listener net.Listener

	// done waits for the server.
	done sync.WaitGroup

	// started reports that start ran.
	started bool
}

// openSite builds the API and binds its listener before any controller starts.
// A taken port then stops gpsu before it touches a fan.
//
// Parameters:
//   - ctx: cancellation for binding.
//   - cfg: the daemon's configuration. Without its API settings, there is
//     no API.
//   - past: the history the API reads. Sessions live there too.
//   - notifications: keeps the notification targets, or is nil without them.
//   - held: what the daemon keeps for its servers. A restore loads the
//     servers and their curves again.
//
// Returns:
//   - *site: the API, or nil for none.
//   - error: a listener that cannot bind.
func (s *Service) openSite(
	ctx context.Context, cfg *config.Serve, past *history, notifications rest.Notifications, held *serverState,
) (*site, error) {
	if cfg.API == nil {
		return nil, nil //nolint:nilnil // No API is configured, and that is not a failure.
	}

	parts, err := s.signIns(ctx, cfg.API, past.store, held.keys)
	if err != nil {
		return nil, err
	}

	signIn, providers, err := s.identityProvider(ctx, cfg, past.store, held)
	if err != nil {
		return nil, err
	}

	listener, err := s.listen(ctx, "tcp", cfg.API.Listen)
	if err != nil {
		return nil, fmt.Errorf("listen for the API on %s: %w", cfg.API.Listen, err)
	}

	hub := live.New(nil)
	roles := access.New(access.Config{Store: past.store, Now: s.now, Log: s.log})
	choices := defaults.New(defaults.Config{
		Store: past.store, Now: s.now, Log: s.log, Longest: cfg.LongestOverride,
	})
	boards := dashboards.New(dashboards.Config{
		Store: past.store, Access: roles, Now: s.now, Log: s.log, Servers: held.running.Names,
	})
	readings := charts.New(charts.Config{
		Store: past.store, Access: roles, Now: s.now, RawRetention: cfg.Store.RawRetention,
	})
	themes := theme.New(theme.Config{Store: past.store, Log: s.log, Now: s.now})

	return &site{
		log: s.log,
		app: web.New(&web.Deps{
			Access: roles, Auth: signIn, Local: signInOf(parts.local), Accounts: accountsOf(parts.local),
			Owner: parts.owners, Factors: parts.factors,
			Charts: readings, Dashboards: boards, History: past.store,
			Overrides: overrides.New(overrides.Config{
				Book: held.book, Bounds: choices, Audit: past.store, Log: s.log, Now: s.now,
			}),
			Defaults: choices, Curves: held.chosen,
			Users: users.New(users.Config{
				Access: roles, Store: past.store, Now: s.now, Log: s.log, Limits: parts.limits,
			}),
			Sessions: store.NewSessions(past.store), Log: s.log, Live: hub, Configs: held.running,
			Status: s.statusOf(cfg, past, held.tracker, held.running, signIn.Issuer),
			Backups: s.backups(cfg, past.store,
				[]backup.Cache{roles, choices, held.chosen, themes, held.stock, providers, parts.limits}, nil),
			Themes:    themes,
			PublicURL: cfg.API.PublicURL, TrustedProxies: cfg.API.TrustedProxies, Profiling: cfg.Profiling.API,
			Notifications: notifications, Inventory: held.stock, Provider: providers, Limits: parts.limits,
			BackupPlan: pages.BackupPlan{
				Dir: cfg.Backups.Dir, Hour: cfg.Backups.Hour, Minute: cfg.Backups.Minute, Keep: cfg.Backups.Keep,
				Scheduled: cfg.Backups.Scheduled,
			},
		}),
		hub: hub, listener: listener, done: sync.WaitGroup{}, started: false,
	}, nil
}

// close shuts the API down. Its event streams end first. Then its server
// closes. It waits briefly for open requests. Before start, it only closes
// the listener.
//
// Parameters:
//   - ctx: the daemon's context for logging.
func (w *site) close(ctx context.Context) {
	if w == nil {
		return
	}

	if !w.started {
		err := w.listener.Close()
		if err != nil {
			w.log.Warn(ctx, "Closing the API listener failed", keyError, err)
		}

		return
	}

	err := w.app.Shutdown()
	if err != nil {
		w.log.Warn(ctx, "Closing the API failed", keyError, err)
	}

	w.done.Wait()
}

// live returns the API's live state.
//
// Returns:
//   - *live.Hub: the live state, or nil without an API.
func (w *site) live() *live.Hub {
	if w == nil {
		return nil
	}

	return w.hub
}

// recorders adds the API's live state to the recorders.
//
// Parameters:
//   - record: the other recorders.
//
// Returns:
//   - recorders: the recorders. They include the live state when there is
//     an API.
func (w *site) recorders(record recorders) recorders {
	if w == nil {
		return record
	}

	return append(record, w.hub)
}

// start serves the API. A server that fails stops the daemon.
//
// Parameters:
//   - stop: stops the daemon with a cause.
func (w *site) start(stop context.CancelCauseFunc) {
	if w == nil {
		return
	}

	w.started = true

	w.done.Go(func() {
		err := w.app.Serve(w.listener)
		if err != nil {
			stop(fmt.Errorf("%w: %w", ErrListener, err))
		}
	})
}

// statusOf returns the status service of the Status page.
//
// Parameters:
//   - cfg: the servers, the listener, and the database.
//   - past: the database to check.
//   - tracker: records each server's ticks.
//   - servers: the servers gpsu runs.
//
// Returns:
//   - *status.Service: the service.
func (s *Service) statusOf(
	cfg *config.Serve, past *history, tracker *status.Tracker, servers *roster, issuer func() string,
) *status.Service {
	return status.New(status.Config{
		Tracker: tracker, Database: past.store, Now: s.now, Servers: servers.statuses, Issuer: issuer,
		Info: status.Info{
			Started: s.now(), Version: version.Version, Commit: version.CommitSHA, MetricsListen: cfg.MetricsListen,
			Driver: string(cfg.Store.Driver), Issuer: "", Config: cfg.Source,
			RawRetention: cfg.Store.RawRetention, RollupRetention: cfg.Store.RollupRetention,
			Local: cfg.API != nil && cfg.API.Local != nil,
		},
	})
}

// signIns sets up signing in. It applies the sign-in limits. It encrypts
// the second factors' secrets again after the seal key changed. It sets up
// local sign-in and makes sure gpsu has an owner. Local sign-in is always
// on. The owner signs in with a local password.
//
// Parameters:
//   - ctx: cancellation.
//   - api: the API's settings: the configuration file's accounts and the URL
//     passkeys belong to.
//   - keep: the store that keeps the accounts and the limits.
//   - keys: encrypt the second factors' secrets, or are nil without a seal
//     key.
//
// Returns:
//   - signInParts: the services that sign users in.
//   - error: a failed import, or a failed query or statement.
func (s *Service) signIns(
	ctx context.Context, api *config.API, keep *store.Store, keys *seal.Keyring,
) (signInParts, error) {
	limits := signin.New(signin.Config{Store: keep, Log: s.log, Now: s.now})

	err := limits.Start(ctx)
	if err != nil {
		return signInParts{}, fmt.Errorf("apply the sign-in limits: %w", err)
	}

	err = s.importAccounts(ctx, api.Local, keep)
	if err != nil {
		return signInParts{}, err
	}

	seconds := factors.New(factors.Config{
		Store: keep, Codes: keep, Passkeys: keep, Audit: keep, Keys: keys, Site: api.PublicURL, Log: s.log,
		Now: s.now,
	})

	err = seconds.Start(ctx)
	if err != nil {
		return signInParts{}, fmt.Errorf("encrypt second factors with the current seal key: %w", err)
	}

	passwords, err := accounts.New(&accounts.Config{
		Limits: limits, Store: keep, Owners: keep, Factors: seconds, Passkeys: seconds, Log: s.log, Now: nil,
	})
	if err != nil {
		return signInParts{}, fmt.Errorf("local accounts: %w", err)
	}

	owners := owner.New(owner.Config{Store: keep, Log: s.log, Now: s.now})

	err = owners.Start(ctx)
	if err != nil {
		return signInParts{}, fmt.Errorf("make sure gpsu has an owner: %w", err)
	}

	return signInParts{local: passwords, owners: owners, limits: limits, factors: seconds}, nil
}

// importAccounts keeps the configuration file's accounts in the store the
// first time gpsu starts with this store. It records the import even when
// the file names no account. Hashes from files or from Vault were read by
// now. gpsu warns at every start while the file still names accounts. It
// ignores them after the import.
//
// Parameters:
//   - ctx: cancellation.
//   - local: the configuration file's accounts, or nil for none.
//   - keep: the store.
//
// Returns:
//   - error: a hash that does not parse, or a failed import.
func (s *Service) importAccounts(ctx context.Context, local *config.Local, keep accounts.Importer) error {
	if local == nil {
		local = &config.Local{Users: nil}
	}

	file := make([]accounts.FileAccount, 0, len(local.Users))

	for _, user := range local.Users {
		hash, err := password.Parse(user.Hash.Reveal())
		if err != nil {
			return fmt.Errorf("api.local.users %s: %w", user.Username, err)
		}

		file = append(file, accounts.FileAccount{Username: user.Username, Role: user.Role, Hash: hash})
	}

	added, err := accounts.Import(ctx, keep, file, s.now())
	if err != nil {
		return fmt.Errorf("import local accounts: %w", err)
	}

	if len(added) > 0 {
		s.log.Info(ctx, "Imported local accounts from the configuration file", keyAccounts, added)
	}

	if len(file) > 0 {
		s.log.Warn(ctx, "gpsu ignores api.local.users. Manage local accounts in the web UI and remove the key")
	}

	return nil
}

// signInOf returns sign-in to the local accounts for authentication.
//
// Parameters:
//   - local: the accounts, or nil without them.
//
// Returns:
//   - authn.Local: the accounts, or a nil interface without them.
//
//nolint:ireturn // A nil interface tells authentication there are no local accounts.
func signInOf(local *accounts.Service) authn.Local {
	if local == nil {
		return nil
	}

	return local
}

// accountsOf returns the local accounts for the pages that manage them.
//
// Parameters:
//   - local: the accounts, or nil without them.
//
// Returns:
//   - pages.Accounts: the accounts, or a nil interface without them.
//
//nolint:ireturn // A nil interface tells the pages there are no local accounts.
func accountsOf(local *accounts.Service) pages.Accounts {
	if local == nil {
		return nil
	}

	return local
}
