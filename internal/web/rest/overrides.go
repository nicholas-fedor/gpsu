// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/overrides"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
)

// Overrides sets and clears the servers' overrides.
type Overrides interface {
	// Clear ends a server's override early.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who ends it.
	//   - server: the server's name.
	//
	// Returns:
	//   - error: [overrides.ErrForbidden], or a failure to store the change.
	Clear(ctx context.Context, actor overrides.Actor, server string) error

	// Get returns a server's active override.
	//
	// Parameters:
	//   - server: the server's name.
	//
	// Returns:
	//   - *control.Override: the override, or nil for none.
	Get(server string) *control.Override

	// HandAll hands every server to the iDRAC for as long as the defaults
	// say.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who hands them off.
	//   - servers: the servers' names.
	//
	// Returns:
	//   - error: [overrides.ErrForbidden], or the servers that could not be
	//     handed off.
	HandAll(ctx context.Context, actor overrides.Actor, servers []string) error

	// Set replaces a server's override.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who sets it.
	//   - server: the server's name.
	//   - request: the override.
	//
	// Returns:
	//   - control.Override: the override set.
	//   - error: [overrides.ErrInvalid], [overrides.ErrForbidden], or a
	//     failure to store it.
	Set(ctx context.Context, actor overrides.Actor, server string, request overrides.Request) (control.Override, error)
}

// Defaults are the override choices.
type Defaults interface {
	// Overrides returns the override choices that apply now.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - defaults.Overrides: the choices.
	//   - error: a failed query.
	Overrides(ctx context.Context) (defaults.Overrides, error)
}

// OverrideChoices are the override choices as /api/v1/overrides shows
// them. Each duration is written like "2h0m0s".
type OverrideChoices struct {
	// Start is the duration an override starts with.
	Start string `json:"start"`

	// Longest is the longest an override may last.
	Longest string `json:"longest"`

	// HandAll is how long handing every server to the iDRAC lasts.
	HandAll string `json:"handAll"`

	// Presets are the durations offered from the shortest.
	Presets []string `json:"presets"`
}

// OverrideRequest is the body of a request to set an override.
type OverrideRequest struct {
	// Kind is "fixed" for a fixed speed, or "auto" to hand control to the
	// iDRAC.
	Kind control.OverrideKind `json:"kind"`

	// Duration is how long the override lasts. An example is "30m". It is at
	// most the longest an override may last. That is a day unless changed.
	Duration string `json:"duration"`

	// Percent is the fixed speed.
	Percent float64 `json:"percent"`
}

// errBadOverride is an override request that cannot be applied.
var errBadOverride = fiber.NewError(fiber.StatusBadRequest,
	`the body must be {"kind": "fixed" or "auto", "percent": 0 to 100, "duration": such as "2h"}`)

// clearOverride ends a server's override.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 or 404 for a request that cannot be applied, or a failure
//     to store the change.
func (s *API) clearOverride(c fiber.Ctx) error {
	name := c.Params("name")
	if _, ok := s.deps.Live.Server(name); !ok {
		return errUnknownServer
	}

	err := s.deps.Overrides.Clear(c.Context(), actorOf(c), name)
	if err != nil {
		return overrideError(err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

// handAll hands every server to the iDRAC for as long as the defaults say.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 for a role that may not hand off, or the servers that
//     could not be handed off.
func (s *API) handAll(c fiber.Ctx) error {
	servers := make([]string, 0, len(s.deps.Live.Servers()))
	for _, server := range s.deps.Live.Servers() {
		servers = append(servers, server.Name)
	}

	err := s.deps.Overrides.HandAll(c.Context(), actorOf(c), servers)
	if err != nil {
		return overrideError(err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

// overrideChoices serves the override choices.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *API) overrideChoices(c fiber.Ctx) error {
	choices, err := s.deps.Defaults.Overrides(c.Context())
	if err != nil {
		return fmt.Errorf("read override choices: %w", err)
	}

	body := OverrideChoices{
		Start: choices.Start.String(), Longest: choices.Longest.String(), HandAll: choices.HandAll.String(),
		Presets: make([]string, 0, len(choices.Presets)),
	}

	for _, preset := range choices.Presets {
		body.Presets = append(body.Presets, preset.String())
	}

	return c.JSON(body)
}

// setOverride sets a server's override from the request body.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400, 403, or 404 for a request that cannot be applied, or a
//     failure to store it.
func (s *API) setOverride(c fiber.Ctx) error {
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
	if err != nil {
		return errBadOverride
	}

	override, err := s.deps.Overrides.Set(c.Context(), actorOf(c), name, overrides.Request{
		Kind: request.Kind, Duration: duration, Percent: request.Percent,
	})
	if err != nil {
		return overrideError(err)
	}

	return c.JSON(override)
}

// actorOf returns the request's user as the overrides see them.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - overrides.Actor: the user.
func actorOf(c fiber.Ctx) overrides.Actor {
	caller := authz.CallerOf(c)

	return overrides.Actor{Access: caller.Access, Subject: caller.User.Subject, Role: caller.User.Role}
}

// overrideError maps an override failure to its response. A refusal says
// why. One reason is the longest an override may last.
//
// Parameters:
//   - err: the failure.
//
// Returns:
//   - error: a 400 or 403, or the failure itself.
func overrideError(err error) error {
	switch {
	case errors.Is(err, overrides.ErrInvalid):
		reason := strings.TrimPrefix(err.Error(), overrides.ErrInvalid.Error()+": ")

		return fiber.NewError(fiber.StatusBadRequest, reason)
	case errors.Is(err, overrides.ErrForbidden):
		return authz.ErrForbidden
	default:
		return fmt.Errorf("override: %w", err)
	}
}
