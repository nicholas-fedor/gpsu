// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/notify"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// alerts are the running notifications.
type alerts struct {
	// recorder reads each tick for events. It does nothing without targets.
	recorder control.Recorder

	// sink takes events from elsewhere, such as a failed backup. It does
	// nothing without targets.
	sink notify.Sink

	// stop says whether any controller failed to hand fan control back,
	// says gpsu stopped, sends what is queued, and returns once done.
	stop func(controllers map[string]*control.Controller)
}

// quiet is a recorder and sink that does nothing, for a daemon without
// targets.
type quiet struct{}

// silenceCheck is how often the watch looks for control loops that stopped
// ticking.
const silenceCheck = 15 * time.Second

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
// names targets. It says gpsu started, and it watches each server for a
// control loop that stops. Notifications run on their own context, so the
// last ones still go out after the controllers stop.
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
		return alerts{recorder: quiet{}, sink: quiet{}, stop: func(map[string]*control.Controller) {}}, nil
	}

	targets := make([]notify.Target, 0, len(cfg.Notifications.Targets))
	for _, target := range cfg.Notifications.Targets {
		targets = append(targets, target.Target)
	}

	notifier, err := notify.New(targets, cfg.Notifications.Policy, s.log)
	if err != nil {
		return alerts{}, fmt.Errorf("notifications: %w", err)
	}

	watch := notify.NewWatch(notifier, linkTo(cfg))
	for i := range cfg.Targets {
		watch.Expect(cfg.Targets[i].Control.Name, cfg.Targets[i].Control.Interval, s.now())
	}

	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))

	var running sync.WaitGroup

	running.Go(func() { notifier.Run(runCtx) })
	running.Go(func() { s.checkSilence(runCtx, watch) })

	notifier.Notify(s.lifecycle("gpsu started", "Watching "+strconv.Itoa(len(cfg.Targets))+" servers."))

	return alerts{
		recorder: watch, sink: notifier,
		stop: func(controllers map[string]*control.Controller) {
			for name, controller := range controllers {
				err := controller.ReleaseErr()
				if err != nil {
					notifier.Notify(notify.NotHandedBack(name, err, s.now()))
				}
			}

			watched := strconv.Itoa(len(cfg.Targets))
			notifier.Notify(s.lifecycle("gpsu stopped", "It stopped watching "+watched+" servers."))
			cancel()
			running.Wait()
		},
	}, nil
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
