// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authz

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/users"
)

// guarded returns the status of a GET through a guard for a caller.
//
// Parameters:
//   - t: the test.
//   - caller: the caller.
//   - guard: the guard.
//
// Returns:
//   - int: the status code.
func guarded(t *testing.T, caller users.Caller, guard fiber.Handler) int {
	t.Helper()

	app := fiber.New()
	app.Get("/", func(c fiber.Ctx) error {
		SetCaller(c, &caller)

		return c.Next()
	}, guard, func(c fiber.Ctx) error {
		assert.Equal(t, caller.User.Subject, CallerOf(c).User.Subject)

		return c.SendStatus(http.StatusNoContent)
	})

	response, err := app.Test(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody))
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())

	return response.StatusCode
}

// callerAs returns a caller of a role who signed in a given way.
//
// Parameters:
//   - role: the role.
//   - via: how they signed in.
//
// Returns:
//   - users.Caller: the caller.
func callerAs(role auth.Role, via users.Via) users.Caller {
	return users.Caller{
		Access: access.DefaultPolicy(role), Via: via, LoginID: "", TokenID: "",
		User: users.User{Subject: string(role), Role: role}, ReadOnly: false,
	}
}

// TestGuards covers each guard letting the right callers through and
// refusing the rest.
func TestGuards(t *testing.T) {
	t.Parallel()

	viewer, admin := callerAs(auth.RoleViewer, users.ViaBrowser), callerAs(auth.RoleAdmin, users.ViaBrowser)
	token := callerAs(auth.RoleAdmin, users.ViaToken)

	assert.Equal(t, http.StatusNoContent, guarded(t, admin, RequireRole(auth.RoleOperator)))
	assert.Equal(t, http.StatusForbidden, guarded(t, viewer, RequireRole(auth.RoleOperator)))
	assert.Equal(t, http.StatusNoContent, guarded(t, viewer, RequireCapability(access.ChartReadings)))
	assert.Equal(t, http.StatusForbidden, guarded(t, viewer, RequireCapability(access.SeeConnection)))
	assert.Equal(t, http.StatusNoContent, guarded(t, admin, RequireInteractive))
	assert.Equal(t, http.StatusForbidden, guarded(t, token, RequireInteractive))

	assert.True(t, ReadOnlyAllows(http.MethodGet))
	assert.False(t, ReadOnlyAllows(http.MethodPut))
}
