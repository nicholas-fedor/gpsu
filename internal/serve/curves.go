// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/curves"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// curveTargets runs the chosen curves on the controllers.
type curveTargets struct {
	// controllers are the controllers by server name. They are set once they
	// are built.
	controllers map[string]*control.Controller
}

var _ curves.Applier = (*curveTargets)(nil)

// SetCurve replaces a server's curve, taking effect at its next tick.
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

// curves returns the service that runs each server's chosen curve, and
// what it runs them on. The controllers join once they are built.
//
// Parameters:
//   - cfg: the servers.
//   - past: the database that keeps the revisions.
//
// Returns:
//   - *curves.Service: the service.
//   - *curveTargets: what it runs the curves on.
func (s *Service) curves(cfg config.Serve, past *history) (*curves.Service, *curveTargets) {
	targets := &curveTargets{controllers: nil}

	return curves.New(curves.Config{
		Store: past.store, Apply: targets, Configured: configuredCurves(cfg.Targets), Now: s.now, Log: s.log,
	}), targets
}

// configuredCurves returns each server's curve from the configuration.
//
// Parameters:
//   - targets: the servers.
//
// Returns:
//   - map[string]curve.Curve: the curves, by server name.
func configuredCurves(targets []config.Target) map[string]curve.Curve {
	configured := make(map[string]curve.Curve, len(targets))
	for i := range targets {
		configured[targets[i].Control.Name] = targets[i].Control.Policy.Curve
	}

	return configured
}
