// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"sync"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/notify"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// alerts are the running notifications.
type alerts struct {
	// recorder reads each tick for events. It does nothing without targets.
	recorder control.Recorder

	// stop says gpsu stopped, sends what is queued, and returns once done.
	stop func()
}

// quiet is a recorder that does nothing, for a daemon without targets.
type quiet struct{}

// Record does nothing.
//
// Parameters:
//   - server: unused.
//   - sample: unused.
func (quiet) Record(string, *control.Sample) {}

// startNotifications starts sending notifications when the configuration
// names targets. It says gpsu started. Notifications run on their own
// context, so the last ones still go out after the controllers stop.
//
// Parameters:
//   - ctx: the daemon's context, whose values are kept.
//   - cfg: the configuration, with its secrets.
//
// Returns:
//   - alerts: the running notifications.
//   - error: a target that cannot be used.
func (s *Service) startNotifications(ctx context.Context, cfg *config.Serve) (alerts, error) {
	if cfg.Notifications == nil || len(cfg.Notifications.Targets) == 0 {
		return alerts{recorder: quiet{}, stop: func() {}}, nil
	}

	targets := make([]notify.Target, 0, len(cfg.Notifications.Targets))
	for _, target := range cfg.Notifications.Targets {
		targets = append(targets, target.Target)
	}

	notifier, err := notify.New(targets, cfg.Notifications.Policy, s.log)
	if err != nil {
		return alerts{}, fmt.Errorf("notifications: %w", err)
	}

	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))

	var running sync.WaitGroup

	running.Go(func() { notifier.Run(runCtx) })

	notifier.Notify(notify.Event{
		Time: s.now(), Server: "", Title: "gpsu started", Link: "", Severity: notify.SeverityInfo,
		Message: "Watching " + strconv.Itoa(len(cfg.Targets)) + " servers.",
	})

	return alerts{
		recorder: notify.NewWatch(notifier, linkTo(cfg)),
		stop: func() {
			notifier.Notify(notify.Event{
				Time: s.now(), Server: "", Title: "gpsu stopped", Link: "", Severity: notify.SeverityInfo,
				Message: "It stopped watching " + strconv.Itoa(len(cfg.Targets)) + " servers.",
			})
			cancel()
			running.Wait()
		},
	}, nil
}

// linkTo returns each server's page, when gpsu serves pages.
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
