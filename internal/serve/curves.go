// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/learn"
	"github.com/nicholas-fedor/gpsu/internal/revisions"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// curveTargets runs the chosen curves on the controllers.
type curveTargets struct {
	// controllers are the controllers by server name. They are set once they
	// are built.
	controllers map[string]*control.Controller
}

var _ revisions.Applier = (*curveTargets)(nil)

// SetCurve replaces a server's curve. The change takes effect at its next
// tick.
//
// Parameters:
//   - server: the server's name.
//   - replacement: the curve, or nil for the configured one.
//
// Returns:
//   - error: [control.ErrCurve] for a curve the policy cannot run, or a
//     server without a controller.
func (t *curveTargets) SetCurve(server string, replacement curve.Curve) error {
	controller, ok := t.controllers[server]
	if !ok {
		return fmt.Errorf("%w: %s", errUnknownServer, server)
	}

	err := controller.SetCurve(replacement)
	if err != nil {
		return fmt.Errorf("server %s: %w", server, err)
	}

	return nil
}

// curves returns the service that runs each server's chosen curve. It also
// returns what the service runs them on. The controllers join once they are
// built.
//
// Parameters:
//   - cfg: the servers.
//   - past: the database that keeps the revisions.
//
// Returns:
//   - *revisions.Service: the service.
//   - *curveTargets: what it runs the curves on.
func (s *Service) curves(cfg *config.Serve, past *history) (*revisions.Service, *curveTargets) {
	targets := &curveTargets{controllers: nil}

	return revisions.New(revisions.Config{
		Store: past.store, Apply: targets, Configured: configuredCurves(cfg.Targets), Now: s.now, Log: s.log,
	}), targets
}

// learner returns the learner that proposes curves for the servers that
// learn.
//
// Parameters:
//   - cfg: the servers and learning's configuration.
//   - past: the database whose ticks it learns from.
//   - chosen: keeps the curves it proposes.
//
// Returns:
//   - *learn.Learner: the learner.
func (s *Service) learner(cfg *config.Serve, past *history, chosen *revisions.Service) *learn.Learner {
	servers := make(map[string]learn.Server, len(cfg.Targets))
	for i := range cfg.Targets {
		target := &cfg.Targets[i].Control

		servers[target.Name] = learn.Server{Limits: target.Limits, Interval: target.Interval}
	}

	return learn.New(learn.Config{
		Ticks: past.store, Curves: chosen, Log: s.log, Now: s.now, Servers: servers, Target: cfg.Learning.Target,
		Margin: cfg.Learning.Margin, Step: cfg.Learning.Step, Window: cfg.Learning.Window,
		MinWindows: cfg.Learning.MinWindows,
	})
}

// configuredCurves returns each server's curve from the configuration.
//
// Parameters:
//   - targets: the servers.
//
// Returns:
//   - map[string]curve.Curve: the curves by server name.
func configuredCurves(targets []config.Target) map[string]curve.Curve {
	configured := make(map[string]curve.Curve, len(targets))
	for i := range targets {
		configured[targets[i].Control.Name] = targets[i].Control.Policy.Curve
	}

	return configured
}
