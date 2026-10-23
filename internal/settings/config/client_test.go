// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
)

// signedIn returns a store holding a sign-in to a server.
//
// Parameters:
//   - t: the test.
//   - server: the server, or "" for no sign-in.
//
// Returns:
//   - *credentials.Store: the store.
func signedIn(t *testing.T, server string) *credentials.Store {
	t.Helper()

	store := credentials.NewStore(filepath.Join(t.TempDir(), "credentials.json"))
	if server != "" {
		require.NoError(t, store.Save(&credentials.Credentials{
			Expiry: time.Now().Add(time.Hour), Server: server, Issuer: "https://id.example", ClientID: "gpsu-cli",
			TokenURL: "https://id.example/token", AccessToken: "access", RefreshToken: "refresh",
		}))
	}

	return store
}

// TestClientSettings covers the client settings. The server and the token
// come from the environment. The server must be an http or https URL with
// a host. Without a stored sign-in, a token is required.
func TestClientSettings(t *testing.T) {
	t.Parallel()

	settings := LoadClient(func(key string) (string, bool) {
		value, ok := map[string]string{EnvServer: "https://gpsu.example/fans", EnvToken: "gpsu_secret"}[key]

		return value, ok
	})

	cfg, err := settings.Resolve(signedIn(t, ""))
	require.NoError(t, err)
	assert.Equal(t, "https://gpsu.example/fans", cfg.Server.String())
	assert.Equal(t, client.Static("gpsu_secret"), cfg.Tokens)

	for name, bad := range map[string]ClientSettings{
		"no server":   {Server: "", Token: "gpsu_secret"},
		"no scheme":   {Server: "gpsu.example", Token: "gpsu_secret"},
		"other":       {Server: "ftp://gpsu.example", Token: "gpsu_secret"},
		"no host":     {Server: "https://", Token: "gpsu_secret"},
		"unparseable": {Server: "http://[::1", Token: "gpsu_secret"},
		"no token":    {Server: "https://gpsu.example", Token: ""},
	} {
		_, err = bad.Resolve(signedIn(t, ""))
		require.ErrorIs(t, err, ErrInvalidSetting, name)
	}

	empty := LoadClient(func(string) (string, bool) { return "", false })
	assert.Equal(t, ClientSettings{Server: "", Token: ""}, empty)
}

// TestClientSettingsSignedIn covers a stored sign-in. It names the server when
// the settings do not. It authenticates its own server only. That server may
// be written with or without a trailing slash. A personal API token wins over
// it. A sign-in that cannot be read is an error.
func TestClientSettingsSignedIn(t *testing.T) {
	t.Parallel()

	store := signedIn(t, "https://gpsu.example")

	cfg, err := ClientSettings{Server: "", Token: ""}.Resolve(store)
	require.NoError(t, err)
	assert.Equal(t, "https://gpsu.example", cfg.Server.String())
	assert.IsType(t, &credentials.Source{}, cfg.Tokens)

	cfg, err = ClientSettings{Server: "https://gpsu.example/", Token: ""}.Resolve(store)
	require.NoError(t, err, "a trailing slash names the same server")
	assert.Equal(t, "https://gpsu.example", cfg.Server.String())

	_, err = ClientSettings{Server: "https://other.example", Token: ""}.Resolve(store)
	require.ErrorIs(t, err, ErrInvalidSetting, "the sign-in is for another server")

	cfg, err = ClientSettings{Server: "", Token: "gpsu_secret"}.Resolve(store)
	require.NoError(t, err)
	assert.Equal(t, client.Static("gpsu_secret"), cfg.Tokens)

	server, err := ClientSettings{Server: "", Token: ""}.ResolveServer(store)
	require.NoError(t, err)
	assert.Equal(t, "https://gpsu.example", server.String())

	_, err = ClientSettings{Server: "", Token: ""}.ResolveServer(signedIn(t, ""))
	require.ErrorIs(t, err, ErrInvalidSetting)

	garbled := credentials.NewStore(filepath.Join(t.TempDir(), "credentials.json"))
	require.NoError(t, os.WriteFile(garbled.Path(), []byte("{"), 0o600))

	_, err = ClientSettings{Server: "https://gpsu.example", Token: ""}.Resolve(garbled)
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrInvalidSetting)
}
