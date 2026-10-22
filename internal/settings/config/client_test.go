// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestClientSettings covers the client settings. The server and the token
// come from the environment. The server must be an http or https URL with
// a host. A token is required.
func TestClientSettings(t *testing.T) {
	t.Parallel()

	settings := LoadClient(func(key string) (string, bool) {
		value, ok := map[string]string{EnvServer: "https://gpsu.example/fans", EnvToken: "gpsu_secret"}[key]

		return value, ok
	})

	cfg, err := settings.Resolve()
	require.NoError(t, err)
	assert.Equal(t, "https://gpsu.example/fans", cfg.Server.String())
	assert.Equal(t, "gpsu_secret", cfg.Token.Reveal())

	for name, bad := range map[string]ClientSettings{
		"no server":   {Server: "", Token: "gpsu_secret"},
		"no scheme":   {Server: "gpsu.example", Token: "gpsu_secret"},
		"other":       {Server: "ftp://gpsu.example", Token: "gpsu_secret"},
		"no host":     {Server: "https://", Token: "gpsu_secret"},
		"unparseable": {Server: "http://[::1", Token: "gpsu_secret"},
		"no token":    {Server: "https://gpsu.example", Token: ""},
	} {
		_, err = bad.Resolve()
		require.ErrorIs(t, err, ErrInvalidSetting, name)
	}

	empty := LoadClient(func(string) (string, bool) { return "", false })
	assert.Equal(t, ClientSettings{Server: "", Token: ""}, empty)
}
