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
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/backup"
	"github.com/nicholas-fedor/gpsu/internal/charts"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/overrides"
	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/revisions"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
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

// site is the API for the daemon's lifetime. A nil *site is no API. Every
// method on it does nothing.
type site struct {
	// log records failures.
	log control.Logger

	// app serves the API.
	app *web.App

	// hub is the servers' live state.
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
//   - book: keeps the overrides and applies them to the controllers.
//   - tracker: records each server's ticks for the Status page.
//   - chosen: runs each server's chosen curve. A restore applies it again.
//   - notifications: keeps the notification targets, or is nil without them.
//
// Returns:
//   - *site: the API, or nil for none.
//   - error: a listener that cannot bind.
func (s *Service) openSite(
	ctx context.Context, cfg *config.Serve, past *history, book overrides.Book, tracker *status.Tracker,
	chosen *revisions.Service, notifications rest.Notifications,
) (*site, error) {
	if cfg.API == nil {
		return nil, nil //nolint:nilnil // No API is configured, and that is not a failure.
	}

	local, err := localAccounts(cfg.API.Local, past.store, s.log)
	if err != nil {
		return nil, err
	}

	listener, err := s.listen(ctx, "tcp", cfg.API.Listen)
	if err != nil {
		return nil, fmt.Errorf("listen for the API on %s: %w", cfg.API.Listen, err)
	}

	servers, names, configs := siteServers(cfg)
	hub := live.New(servers)
	roles := access.New(access.Config{Store: past.store, Now: s.now, Log: s.log})
	choices := defaults.New(defaults.Config{
		Store: past.store, Now: s.now, Log: s.log, Longest: cfg.LongestOverride,
	})
	boards := dashboards.New(dashboards.Config{
		Store: past.store, Access: roles, Now: s.now, Log: s.log, Servers: names,
	})
	readings := charts.New(charts.Config{
		Store: past.store, Access: roles, Now: s.now, RawRetention: cfg.Store.RawRetention,
	})
	themes := theme.New(theme.Config{Store: past.store, Log: s.log, Now: s.now})

	return &site{
		log: s.log,
		app: web.New(&web.Deps{
			Access: roles, Auth: authenticator(cfg.API.Auth), Local: signInOf(local), Accounts: accountsOf(local),
			ProviderName: cfg.API.ProviderName,
			Charts:       readings, Dashboards: boards, History: past.store,
			Overrides: overrides.New(overrides.Config{
				Book: book, Bounds: choices, Audit: past.store, Log: s.log, Now: s.now,
			}),
			Defaults: choices, Curves: chosen,
			Users: users.New(users.Config{
				Access: roles, Store: past.store, Now: s.now, Log: s.log, SessionLifetime: authn.SessionLifetime,
			}),
			Sessions: store.NewSessions(past.store), Log: s.log, Live: hub, Configs: configs,
			Status:    s.statusOf(cfg, past, tracker),
			Backups:   s.backups(cfg, past.store, []backup.Cache{roles, choices, chosen, themes}, nil),
			Themes:    themes,
			PublicURL: cfg.API.PublicURL, TrustedProxies: cfg.API.TrustedProxies, Profiling: cfg.Profiling.API,
			Notifications: notifications,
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
//
// Returns:
//   - *status.Service: the service.
func (s *Service) statusOf(cfg *config.Serve, past *history, tracker *status.Tracker) *status.Service {
	servers := make([]status.Server, 0, len(cfg.Targets))

	for i := range cfg.Targets {
		target := &cfg.Targets[i]

		servers = append(servers, status.Server{
			Connection: status.Connection{}, Name: target.Control.Name, Address: target.Session.Address,
			Observe: target.Control.Observe,
		})
	}

	return status.New(status.Config{
		Tracker: tracker, Database: past.store, Now: s.now, Servers: servers, Info: status.Info{
			Started: s.now(), Version: version.Version, Commit: version.CommitSHA, MetricsListen: cfg.MetricsListen,
			Driver: string(cfg.Store.Driver), Issuer: issuerOf(cfg.API), Config: cfg.Source,
			RawRetention: cfg.Store.RawRetention, RollupRetention: cfg.Store.RollupRetention,
			Local: cfg.API != nil && cfg.API.Local != nil,
		},
	})
}

// siteServers describes the configured servers for the API and the pages.
//
// Parameters:
//   - cfg: the configuration.
//
// Returns:
//   - []live.Server: each server for the live state.
//   - []string: their names.
//   - map[string]control.Config: each one's controller configuration by
//     name.
func siteServers(cfg *config.Serve) ([]live.Server, []string, map[string]control.Config) {
	servers := make([]live.Server, 0, len(cfg.Targets))
	names := make([]string, 0, len(cfg.Targets))
	configs := make(map[string]control.Config, len(cfg.Targets))

	for i := range cfg.Targets {
		target := &cfg.Targets[i].Control

		names = append(names, target.Name)
		configs[target.Name] = *target

		servers = append(servers, live.Server{
			Name: target.Name, IntervalSeconds: target.Interval.Seconds(), Observe: target.Observe,
		})
	}

	return servers, names, configs
}

// authenticator returns sign-in through the identity provider.
//
// Parameters:
//   - cfg: the provider's clients and roles, or nil without a provider.
//
// Returns:
//   - authn.Authenticator: the authenticator, or nil without a provider.
//
//nolint:ireturn // A nil interface tells the web server there is no provider.
func authenticator(cfg *auth.Config) authn.Authenticator {
	if cfg == nil {
		return nil
	}

	return auth.New(*cfg)
}

// issuerOf returns the identity provider's issuer for the Status page.
//
// Parameters:
//   - api: the API configuration.
//
// Returns:
//   - string: the issuer, or "" without a provider.
func issuerOf(api *config.API) string {
	if api.Auth == nil {
		return ""
	}

	return api.Auth.Web.Issuer
}

// localAccounts returns the local accounts. Their hashes were read from
// files or from Vault by now. The accounts made in the web UI live in the
// store.
//
// Parameters:
//   - local: the configuration file's accounts, or nil without local sign-in.
//   - keep: the store that keeps the accounts made in the web UI.
//   - log: records a failure to write the audit log.
//
// Returns:
//   - *accounts.Service: the accounts, or nil without local sign-in.
//   - error: a hash from Vault that does not parse.
func localAccounts(local *config.Local, keep accounts.Store, log accounts.Logger) (*accounts.Service, error) {
	if local == nil {
		return nil, nil //nolint:nilnil // No local accounts are configured, and that is not a failure.
	}

	list := make([]accounts.Account, 0, len(local.Users))

	for _, user := range local.Users {
		hash, err := password.Parse(user.Hash.Reveal())
		if err != nil {
			return nil, fmt.Errorf("api.local.users %s: %w", user.Username, err)
		}

		list = append(list, accounts.Account{Username: user.Username, Role: user.Role, Hash: hash})
	}

	service, err := accounts.New(&accounts.Config{Store: keep, Log: log, Now: nil, Accounts: list})
	if err != nil {
		return nil, fmt.Errorf("local accounts: %w", err)
	}

	return service, nil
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
