// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authz

import (
	"slices"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/users"
)

// callerKey keys the request's user in its locals.
type callerKey struct{}

// Refusals.
var (
	// ErrForbidden is a user whose role does not allow the request.
	ErrForbidden = fiber.NewError(fiber.StatusForbidden, "not allowed for this role")

	// ErrInteractive is a request a personal API token may not make.
	ErrInteractive = fiber.NewError(fiber.StatusForbidden, "not allowed with a personal API token")

	// ErrReadOnly is a personal API token that may only read.
	ErrReadOnly = fiber.NewError(fiber.StatusForbidden, "this personal API token may only read")
)

// readMethods are the methods a read-only token may use.
var readMethods = []string{fiber.MethodGet, fiber.MethodHead}

// CallerOf returns the request's user. [SetCaller] sets it.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - users.Caller: the user.
func CallerOf(c fiber.Ctx) users.Caller {
	return fiber.Locals[users.Caller](c, callerKey{})
}

// ReadOnlyAllows reports whether a read-only token may make a request.
//
// Parameters:
//   - method: the request's method.
//
// Returns:
//   - bool: true for a method that only reads.
func ReadOnlyAllows(method string) bool {
	return slices.Contains(readMethods, method)
}

// RequireCapability refuses a request whose role does not have a
// capability.
//
// Parameters:
//   - capability: the capability.
//
// Returns:
//   - fiber.Handler: the check.
func RequireCapability(capability access.Capability) fiber.Handler {
	return func(c fiber.Ctx) error {
		if !CallerOf(c).Access.Can(capability) {
			return ErrForbidden
		}

		return c.Next()
	}
}

// RequireInteractive refuses a request made with a personal API token. A
// leaked token then cannot make more tokens or manage users.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 for a personal API token.
func RequireInteractive(c fiber.Ctx) error {
	if CallerOf(c).Via == users.ViaToken {
		return ErrInteractive
	}

	return c.Next()
}

// RequireRole refuses a user whose role does not allow what the route does.
//
// Parameters:
//   - need: the role required.
//
// Returns:
//   - fiber.Handler: the check.
func RequireRole(need auth.Role) fiber.Handler {
	return func(c fiber.Ctx) error {
		if !CallerOf(c).User.Role.Allows(need) {
			return ErrForbidden
		}

		return c.Next()
	}
}

// SetCaller records the request's authenticated user.
//
// Parameters:
//   - c: the request.
//   - caller: the user.
func SetCaller(c fiber.Ctx, caller *users.Caller) {
	fiber.Locals(c, callerKey{}, *caller)
}
