// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
)

// Overrides sets and clears the servers' overrides, applying them to the
// controllers and keeping them across restarts.
type Overrides interface {
	// Clear ends a server's override.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - server: the server's name.
	//
	// Returns:
	//   - error: a failure to store the change.
	Clear(ctx context.Context, server string) error

	// Get returns a server's active override.
	//
	// Parameters:
	//   - server: the server's name.
	//
	// Returns:
	//   - *control.Override: the override, or nil for none.
	Get(server string) *control.Override

	// Set replaces a server's override.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - server: the server's name.
	//   - override: the override.
	//
	// Returns:
	//   - error: [control.ErrOverride], or a failure to store it.
	Set(ctx context.Context, server string, override *control.Override) error
}

// OverrideRequest is the body of a request to set an override.
type OverrideRequest struct {
	// Kind is "fixed" for a fixed speed, or "auto" to hand control to the
	// iDRAC.
	Kind control.OverrideKind `json:"kind"`

	// Duration is how long the override lasts, such as "30m", at most a day.
	Duration string `json:"duration"`

	// Percent is the fixed speed.
	Percent float64 `json:"percent"`
}

// Audit actions of overrides.
const (
	actionOverrideSet   = "override-set"
	actionOverrideClear = "override-clear"
)

// maxOverride is the longest an override may last, so a forgotten one ends.
const maxOverride = 24 * time.Hour

// errBadOverride is an override request that cannot be applied.
var errBadOverride = fiber.NewError(fiber.StatusBadRequest,
	`the body must be {"kind": "fixed" or "auto", "percent": 0 to 100, "duration": up to "24h"}`)

// clearOverride ends a server's override.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a server gpsu does not control, or a failure to store
//     the change.
func (s *App) clearOverride(c fiber.Ctx) error {
	name := c.Params("name")
	if _, ok := s.deps.Live.Server(name); !ok {
		return errUnknownServer
	}

	err := s.deps.Overrides.Clear(c.Context(), name)
	if err != nil {
		return fmt.Errorf("clear override: %w", err)
	}

	s.recordOn(c.Context(), authz.CallerOf(c).User.Subject, actionOverrideClear, name, "")

	return c.SendStatus(fiber.StatusNoContent)
}

// setOverride sets a server's override from the request body. A fixed speed
// needs an operator, and handing the fans to the iDRAC needs a role that may.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400 or 404 for a bad request, or a failure to store it.
func (s *App) setOverride(c fiber.Ctx) error {
	name := c.Params("name")
	if _, ok := s.deps.Live.Server(name); !ok {
		return errUnknownServer
	}

	var request OverrideRequest

	err := decodeStrict(c.Body(), &request)
	if err != nil {
		return errBadOverride
	}

	duration, err := time.ParseDuration(request.Duration)
	if err != nil || duration <= 0 || duration > maxOverride {
		return errBadOverride
	}

	caller := authz.CallerOf(c)

	allowed := caller.User.Role.Allows(auth.RoleOperator)
	if request.Kind == control.OverrideAuto {
		allowed = caller.Access.Can(access.HandToIDRAC)
	}

	if !allowed {
		return authz.ErrForbidden
	}

	actor := caller.User.Subject
	override := control.Override{
		Expires: s.now().Add(duration), Actor: actor, Kind: request.Kind, Percent: request.Percent,
	}

	err = s.deps.Overrides.Set(c.Context(), name, &override)
	if errors.Is(err, control.ErrOverride) {
		return errBadOverride
	}

	if err != nil {
		return fmt.Errorf("set override: %w", err)
	}

	s.recordOn(c.Context(), actor, actionOverrideSet, name,
		fmt.Sprintf("%s %g%% for %s", override.Kind, override.Percent, duration))

	return c.JSON(override)
}
