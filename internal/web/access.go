// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
)

// Access shows and changes what each role may do.
type Access interface {
	// Reset returns every role to its defaults.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//
	// Returns:
	//   - error: a failed statement.
	Reset(ctx context.Context, actor string) error

	// Save replaces the admin's changes to the defaults.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - settings: the changes.
	//
	// Returns:
	//   - error: [access.ErrInvalid], or a failed statement.
	Save(ctx context.Context, actor string, settings access.Settings) error

	// Table returns every role's policy and the limits.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - access.Table: the policies and limits.
	//   - error: a failed query.
	Table(ctx context.Context) (access.Table, error)
}

// Errors of access.
var (
	// errNoCapability is a role that does not have a capability the request
	// needs.
	errNoCapability = fiber.NewError(fiber.StatusForbidden, "not allowed for this role")

	// errReadOnly is a personal API token that may only read.
	errReadOnly = fiber.NewError(fiber.StatusForbidden, "this personal API token may only read")
)

// readMethods are the methods a read-only token may use.
var readMethods = []string{fiber.MethodGet, fiber.MethodHead}

// getAccess serves every role's policy and the limits.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query.
func (s *App) getAccess(c fiber.Ctx) error {
	table, err := s.deps.Access.Table(c.Context())
	if err != nil {
		return fmt.Errorf("read access: %w", err)
	}

	return c.JSON(table)
}

// putAccess replaces the admin's changes to the defaults from the request
// body.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400 for settings an admin may not save, or a failed
//     statement.
func (s *App) putAccess(c fiber.Ctx) error {
	var settings access.Settings

	err := decodeStrict(c.Body(), &settings)
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "the body must be access settings")
	}

	err = s.deps.Access.Save(c.Context(), callerOf(c).User.Subject, settings)
	if errors.Is(err, access.ErrInvalid) {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}

	if err != nil {
		return fmt.Errorf("save access: %w", err)
	}

	return s.getAccess(c)
}

// resetAccess returns every role to its defaults.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement.
func (s *App) resetAccess(c fiber.Ctx) error {
	err := s.deps.Access.Reset(c.Context(), callerOf(c).User.Subject)
	if err != nil {
		return fmt.Errorf("reset access: %w", err)
	}

	return s.getAccess(c)
}

// requireCapability refuses a request whose role does not have a capability.
//
// Parameters:
//   - capability: the capability.
//
// Returns:
//   - fiber.Handler: the check.
func requireCapability(capability access.Capability) fiber.Handler {
	return func(c fiber.Ctx) error {
		caller := callerOf(c)
		if !caller.Access.Can(capability) {
			return errNoCapability
		}

		return c.Next()
	}
}

// readOnlyAllows reports whether a read-only token may make a request.
//
// Parameters:
//   - method: the request's method.
//
// Returns:
//   - bool: true for a method that only reads.
func readOnlyAllows(method string) bool {
	return slices.Contains(readMethods, method)
}
