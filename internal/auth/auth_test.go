// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth/authtest"
)

// TestRoleAllows covers each role's permissions.
func TestRoleAllows(t *testing.T) {
	t.Parallel()

	assert.True(t, RoleAdmin.Allows(RoleAdmin))
	assert.True(t, RoleAdmin.Allows(RoleOperator))
	assert.True(t, RoleAdmin.Allows(RoleViewer))
	assert.True(t, RoleOperator.Allows(RoleOperator))
	assert.True(t, RoleOperator.Allows(RoleViewer))
	assert.False(t, RoleOperator.Allows(RoleAdmin))
	assert.True(t, RoleViewer.Allows(RoleViewer))
	assert.False(t, RoleViewer.Allows(RoleOperator))
	assert.False(t, Role("").Allows(RoleViewer))
	assert.False(t, RoleAdmin.Allows("owner"), "an unknown need is never met")

	assert.True(t, RoleOperator.Valid())
	assert.False(t, Role("root").Valid())
}

// TestRetryAfter covers discovery being retried once the interval passes.
func TestRetryAfter(t *testing.T) {
	t.Parallel()

	provider := authtest.New(t)
	authenticator := New(Config{
		Web: Client{Issuer: provider.Issuer(), ID: "web", Secret: ""}, RedirectURL: "", CLI: nil,
		Roles: Roles{Admins: nil, Operators: nil, Viewers: nil},
	})

	now := time.Unix(0, 0)
	authenticator.now = func() time.Time { return now }

	provider.SetDown(true)

	_, err := authenticator.Begin(t.Context())
	require.ErrorIs(t, err, ErrUnavailable)

	provider.SetDown(false)
	now = now.Add(retryAfter)

	_, err = authenticator.Begin(t.Context())
	require.NoError(t, err)
}
