// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"io/fs"
	"testing"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// resolveServe binds the serve flags to a fresh flag set and parses args. It
// then resolves against env. No file can be read.
//
// Parameters:
//   - t: the test.
//   - args: the command-line flags.
//   - env: the environment.
//
// Returns:
//   - config.Serve: the resolved configuration.
//   - error: the resolution error.
func resolveServe(t *testing.T, args []string, env map[string]string) (config.Serve, error) {
	t.Helper()

	set := pflag.NewFlagSet("serve", pflag.ContinueOnError)
	serveFlags := &Serve{}
	serveFlags.Bind(set)
	require.NoError(t, set.Parse(args))

	return serveFlags.Resolve(
		func(key string) (string, bool) {
			value, ok := env[key]

			return value, ok
		},
		func(name string) ([]byte, error) {
			return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
		},
	)
}

// TestServeResolve covers where each startup setting comes from. A flag wins
// over the environment. The environment wins over the default. A switch
// takes no value.
func TestServeResolve(t *testing.T) {
	t.Parallel()

	env := map[string]string{"GPSU_PUBLIC_URL": "https://gpsu.example", "GPSU_METRICS_LISTEN": ":9100"}

	serve, err := resolveServe(t, nil, env)
	require.NoError(t, err)
	assert.Equal(t, ":9100", serve.MetricsListen)
	assert.Equal(t, config.DefaultAPIListen, serve.API.Listen)
	assert.False(t, serve.Profiling.API)
	assert.False(t, serve.Observe)

	serve, err = resolveServe(t, []string{
		"--metrics-listen", ":9200", "--listen", ":8081", "--pprof-api", "--public-url", "https://other.example",
	}, env)
	require.NoError(t, err)
	assert.Equal(t, ":9200", serve.MetricsListen)
	assert.Equal(t, ":8081", serve.API.Listen)
	assert.True(t, serve.Profiling.API)
	assert.Equal(t, "https://other.example", serve.API.PublicURL.String())
}

// TestServeResolveObserve covers --observe for every server.
func TestServeResolveObserve(t *testing.T) {
	t.Parallel()

	serve, err := resolveServe(t, []string{"--observe"}, map[string]string{"GPSU_PUBLIC_URL": "https://gpsu.example"})
	require.NoError(t, err)
	assert.True(t, serve.Observe)
}

// TestServeResolveInvalid covers a startup setting that does not resolve. It
// is an invalid setting. So is one from an unbound flag set.
func TestServeResolveInvalid(t *testing.T) {
	t.Parallel()

	_, err := resolveServe(t, nil, nil)
	require.ErrorIs(t, err, config.ErrInvalidSetting)

	_, err = resolveServe(t, []string{"--seal-key-file", "missing"}, map[string]string{
		"GPSU_PUBLIC_URL": "https://gpsu.example",
	})
	require.ErrorIs(t, err, config.ErrInvalidSetting)

	_, err = (&Serve{}).Resolve(
		func(string) (string, bool) { return "", false },
		func(string) ([]byte, error) { return nil, fs.ErrNotExist },
	)
	require.ErrorIs(t, err, config.ErrInvalidSetting)
}
