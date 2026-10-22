// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"path/filepath"
	"testing"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// clientEnv is an environment with a server and a token.
//
// Parameters:
//   - key: the variable name.
//
// Returns:
//   - string: the value.
//   - bool: whether it is set.
func clientEnv(key string) (string, bool) {
	value, ok := map[string]string{config.EnvServer: "https://env.example", config.EnvToken: "gpsu_secret"}[key]

	return value, ok
}

// TestClientResolve covers the server flag. Passed, it wins over the
// environment. Left out, the environment applies. A bad value is an invalid
// setting. A command that signs in resolves only the server.
func TestClientResolve(t *testing.T) {
	t.Parallel()

	store := credentials.NewStore(filepath.Join(t.TempDir(), "credentials.json"))

	for args, want := range map[string]string{"": "https://env.example", "https://flag.example": "https://flag.example"} {
		set := pflag.NewFlagSet("status", pflag.ContinueOnError)
		client := &Client{}
		client.Bind(set)

		if args != "" {
			require.NoError(t, set.Parse([]string{"--server", args}))
		}

		cfg, err := client.Resolve(clientEnv, store)
		require.NoError(t, err)
		assert.Equal(t, want, cfg.Server.String())
	}

	set := pflag.NewFlagSet("status", pflag.ContinueOnError)
	client := &Client{}
	client.Bind(set)
	require.NoError(t, set.Parse([]string{"--server", "gpsu.example"}))

	_, err := client.Resolve(clientEnv, store)
	require.ErrorIs(t, err, config.ErrInvalidSetting)

	_, err = client.ResolveServer(clientEnv, store)
	require.ErrorIs(t, err, config.ErrInvalidSetting)

	set = pflag.NewFlagSet("login", pflag.ContinueOnError)
	client = &Client{}
	client.Bind(set)

	server, err := client.ResolveServer(clientEnv, store)
	require.NoError(t, err)
	assert.Equal(t, "https://env.example", server.String())
}
