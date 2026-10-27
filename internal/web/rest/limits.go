// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
)

// Limits keeps the limits on signing in. [signin.Service] implements it.
type Limits interface {
	// Limits returns the limits in force.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - signin.Limits: the limits.
	//   - error: a failed query.
	Limits(ctx context.Context) (signin.Limits, error)

	// Reset returns every limit to its default.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin's subject.
	//
	// Returns:
	//   - error: a failed statement.
	Reset(ctx context.Context, actor string) error

	// Save replaces the limits an admin set.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin's subject.
	//   - set: the limits. A zero limit keeps its default.
	//
	// Returns:
	//   - error: [signin.ErrInvalid], or a failed statement.
	Save(ctx context.Context, actor string, set *signin.Limits) error

	// Set returns the limits an admin set.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - signin.Limits: the limits set. An unset limit is zero.
	//   - error: a failed query.
	Set(ctx context.Context) (signin.Limits, error)
}

// SignInLimits are the limits on signing in as the API writes them.
// Durations read like "12h". An empty or zero limit an admin sets keeps its
// default.
type SignInLimits struct {
	// IdleTimeout ends a browser login unused this long.
	IdleTimeout string `json:"idleTimeout,omitempty"`

	// SessionLength ends a browser login this long after it began.
	SessionLength string `json:"sessionLength,omitempty"`

	// FirstWait is the wait after the free failures.
	FirstWait string `json:"firstWait,omitempty"`

	// LongestWait is the longest wait after failures.
	LongestWait string `json:"longestWait,omitempty"`

	// Failures are the failed sign-ins in a row before a wait.
	Failures int `json:"failures,omitempty"`

	// RequireSecondFactor makes every local account set up a second factor.
	RequireSecondFactor bool `json:"requireSecondFactor,omitempty"`
}

// SignInLimitsView is what an admin set and what is in force.
type SignInLimitsView struct {
	// Set are the limits an admin set.
	Set SignInLimits `json:"set"`

	// InForce are the limits in force with every default filled in.
	InForce SignInLimits `json:"inForce"`
}

// registerLimits installs the routes of the limits on signing in.
//
// Parameters:
//   - v1: the group the routes go under.
func (s *API) registerLimits(v1 fiber.Router) {
	if s.deps.Limits == nil {
		return
	}

	admin := authz.RequireRole(auth.RoleAdmin)
	v1.Get("/settings/sign-in-limits", admin, s.getLimits)
	v1.Put("/settings/sign-in-limits", admin, s.putLimits)
	v1.Delete("/settings/sign-in-limits", admin, s.resetLimits)
}

// getLimits serves the limits set and in force.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query.
func (s *API) getLimits(c fiber.Ctx) error {
	set, err := s.deps.Limits.Set(c.Context())
	if err != nil {
		return fmt.Errorf("read the sign-in limits: %w", err)
	}

	inForce, err := s.deps.Limits.Limits(c.Context())
	if err != nil {
		return fmt.Errorf("read the sign-in limits: %w", err)
	}

	return c.JSON(SignInLimitsView{Set: limitsJSON(&set), InForce: limitsJSON(&inForce)})
}

// putLimits replaces the limits an admin set from the request body.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400 for limits that do not read or fall outside their bounds,
//     or a failed statement.
func (s *API) putLimits(c fiber.Ctx) error {
	var body SignInLimits

	err := decodeStrict(c.Body(), &body)
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "the body must be sign-in limits")
	}

	set, err := limitsFrom(&body)
	if err == nil {
		err = s.deps.Limits.Save(c.Context(), authz.CallerOf(c).User.Subject, &set)
	}

	if errors.Is(err, signin.ErrInvalid) {
		return fiber.NewError(fiber.StatusBadRequest, strings.TrimPrefix(err.Error(), signin.ErrInvalid.Error()+": "))
	}

	if err != nil {
		return fmt.Errorf("save the sign-in limits: %w", err)
	}

	return s.getLimits(c)
}

// resetLimits returns every limit to its default.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement.
func (s *API) resetLimits(c fiber.Ctx) error {
	err := s.deps.Limits.Reset(c.Context(), authz.CallerOf(c).User.Subject)
	if err != nil {
		return fmt.Errorf("reset the sign-in limits: %w", err)
	}

	return s.getLimits(c)
}

// limitsFrom reads limits from the API's form.
//
// Parameters:
//   - body: the limits as sent.
//
// Returns:
//   - signin.Limits: the limits.
//   - error: [signin.ErrInvalid] naming a value that does not read.
func limitsFrom(body *SignInLimits) (signin.Limits, error) {
	text := signin.Text{
		IdleTimeout: body.IdleTimeout, SessionLength: body.SessionLength, Failures: "", FirstWait: body.FirstWait,
		LongestWait: body.LongestWait, RequireSecondFactor: body.RequireSecondFactor,
	}

	if body.Failures != 0 {
		text.Failures = strconv.Itoa(body.Failures)
	}

	return text.Limits() //nolint:wrapcheck // The error names the value to fix.
}

// limitsJSON writes limits in the API's form. A zero limit is left out.
//
// Parameters:
//   - limits: the limits.
//
// Returns:
//   - SignInLimits: the limits.
func limitsJSON(limits *signin.Limits) SignInLimits {
	text := limits.Text()

	return SignInLimits{
		IdleTimeout: text.IdleTimeout, SessionLength: text.SessionLength, FirstWait: text.FirstWait,
		LongestWait: text.LongestWait, Failures: limits.Failures, RequireSecondFactor: limits.RequireSecondFactor,
	}
}
