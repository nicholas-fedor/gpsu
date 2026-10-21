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
	assert.True(t, RoleAdmin.Allows(RoleViewer))
	assert.True(t, RoleViewer.Allows(RoleViewer))
	assert.False(t, RoleViewer.Allows(RoleAdmin))
	assert.False(t, Role("").Allows(RoleViewer))
}

// TestRetryAfter covers discovery being retried once the interval passes.
func TestRetryAfter(t *testing.T) {
	t.Parallel()

	provider := authtest.New(t)
	authenticator := New(Config{
		Web: Client{Issuer: provider.Issuer(), ID: "web", Secret: ""}, RedirectURL: "", CLI: nil, Roles: Roles{},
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
