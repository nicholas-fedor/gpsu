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

// serveConfig is a valid configuration file with one server that is not in
// observe mode.
const serveConfig = `servers:
  - {name: r730xd, host: idrac.example, username: gpsu, passwordFile: password, template: quiet}
`

// resolveServe binds the serve flags to a fresh flag set and parses args. It
// then resolves against env and a password file beside a configuration file at
// configPath.
//
// Parameters:
//   - t: the test.
//   - args: the command-line flags.
//   - env: the environment.
//   - configPath: where the configuration file is readable, or "" for nowhere.
//
// Returns:
//   - config.Serve: the resolved configuration.
//   - error: the resolution error.
func resolveServe(t *testing.T, args []string, env map[string]string, configPath string) (config.Serve, error) {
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
			switch name {
			case configPath:
				return []byte(serveConfig), nil
			case "password":
				return []byte("p"), nil
			default:
				return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
			}
		},
	)
}

// TestServeResolvePath covers where the configuration file comes from. The
// flag wins over the environment. The environment wins over the default.
func TestServeResolvePath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		env  map[string]string
		name string
		want string
		args []string
	}{
		{name: "default", env: nil, args: nil, want: config.DefaultConfigFile},
		{name: "environment", env: map[string]string{config.EnvConfig: "env.yaml"}, args: nil, want: "env.yaml"},
		{
			name: "flag", env: map[string]string{config.EnvConfig: "env.yaml"},
			args: []string{"--config", "flag.yaml"}, want: "flag.yaml",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			serve, err := resolveServe(t, test.args, test.env, test.want)
			require.NoError(t, err)
			assert.False(t, serve.Targets[0].Control.Observe)
		})
	}
}

// TestServeResolveObserve covers --observe overriding every server.
func TestServeResolveObserve(t *testing.T) {
	t.Parallel()

	serve, err := resolveServe(t, []string{"--observe", "--config", "c.yaml"}, nil, "c.yaml")
	require.NoError(t, err)
	assert.True(t, serve.Targets[0].Control.Observe)
}

// TestServeResolveInvalid covers a missing file staying an invalid setting. It
// also covers an unbound flag set falling back to the default file.
func TestServeResolveInvalid(t *testing.T) {
	t.Parallel()

	_, err := resolveServe(t, nil, nil, "")
	require.ErrorIs(t, err, config.ErrInvalidSetting)

	_, err = (&Serve{}).Resolve(
		func(string) (string, bool) { return "", false },
		func(string) ([]byte, error) { return nil, fs.ErrNotExist },
	)
	require.ErrorIs(t, err, config.ErrInvalidSetting)
}
