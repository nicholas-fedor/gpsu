// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth/authtest"
)

// configOf returns a provider's configuration with a command-line client.
//
// Parameters:
//   - issuer: the provider's issuer.
//
// Returns:
//   - *Config: the configuration.
func configOf(issuer string) *Config {
	return &Config{
		Name: "Authentik", Web: Client{Issuer: issuer, ID: "web", Secret: "secret"}, RedirectURL: "",
		CLI:   []Client{{Issuer: issuer, ID: "cli", Secret: ""}},
		Roles: Roles{Admins: nil, Operators: nil, Viewers: nil},
	}
}

// TestLive covers the live authenticator. Without a provider, every sign-in
// and token is refused. A provider set later works at once. A sign-in that
// began with another provider fails before any code is exchanged. Removing
// the provider refuses again.
func TestLive(t *testing.T) {
	t.Parallel()

	live := NewLive()
	assert.False(t, live.Enabled())
	assert.Empty(t, live.Name())
	assert.Empty(t, live.Issuer())
	assert.Empty(t, live.CLIClients())

	_, err := live.Begin(t.Context())
	require.ErrorIs(t, err, ErrNoProvider)

	_, err = live.Finish(t.Context(), Login{}, "", "")
	require.ErrorIs(t, err, ErrNoProvider)

	_, err = live.Bearer(t.Context(), "token")
	require.ErrorIs(t, err, ErrNoProvider)

	provider := authtest.New(t)
	live.Set(configOf(provider.Issuer()))
	assert.True(t, live.Enabled())
	assert.Equal(t, "Authentik", live.Name())
	assert.Equal(t, provider.Issuer(), live.Issuer())
	assert.Len(t, live.CLIClients(), 1)

	login, err := live.Begin(t.Context())
	require.NoError(t, err)
	assert.Equal(t, provider.Issuer(), login.Issuer)

	login.Issuer = "https://old.example/"

	_, err = live.Finish(t.Context(), login, login.State, "code")
	require.ErrorIs(t, err, ErrUnauthenticated)
	require.ErrorIs(t, err, errSwapped)

	live.Set(nil)
	assert.False(t, live.Enabled())
}

// TestCheck covers discovering a provider's issuers before it is saved. An
// issuer that does not answer is named.
func TestCheck(t *testing.T) {
	t.Parallel()

	provider := authtest.New(t)
	require.NoError(t, New(*configOf(provider.Issuer())).Check(t.Context()))

	cfg := configOf(provider.Issuer())
	cfg.CLI = append(cfg.CLI, Client{Issuer: "http://127.0.0.1:1/missing", ID: "other", Secret: ""})

	err := New(*cfg).Check(t.Context())
	require.ErrorIs(t, err, ErrUnavailable)
	assert.Contains(t, err.Error(), "127.0.0.1:1")
}
