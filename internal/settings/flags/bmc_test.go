// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"io/fs"
	"testing"
	"time"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// resolve binds the BMC flags to a fresh flag set and parses args. It then
// resolves against env and files.
//
// Parameters:
//   - t: the test.
//   - args: the command-line flags.
//   - env: the environment.
//   - files: the readable files.
//
// Returns:
//   - lanplus.Config: the resolved session configuration.
//   - error: the resolution error.
func resolve(t *testing.T, args []string, env, files map[string]string) (lanplus.Config, error) {
	t.Helper()

	set := pflag.NewFlagSet("probe", pflag.ContinueOnError)
	bmc := &BMC{}
	bmc.Bind(set)
	require.NoError(t, set.Parse(args))

	cfg, err := bmc.Resolve(
		func(key string) (string, bool) {
			value, ok := env[key]

			return value, ok
		},
		func(name string) ([]byte, error) {
			contents, ok := files[name]
			if !ok {
				return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
			}

			return []byte(contents), nil
		},
	)

	return cfg, err
}

// base is an environment that resolves on its own.
var base = map[string]string{
	config.EnvBMCHost: "env-host", config.EnvBMCUsername: "gpsu", config.EnvBMCPassword: "calvin",
	config.EnvBMCCipherSuites: "3", config.EnvBMCTimeout: "5s",
}

// TestResolvePrecedence covers each passed flag winning over its variable. It
// also covers each unpassed flag leaving the variable alone.
func TestResolvePrecedence(t *testing.T) {
	t.Parallel()

	cfg, err := resolve(t, nil, base, nil)
	require.NoError(t, err)
	assert.Equal(t, "env-host", cfg.Address)
	assert.Equal(t, []uint8{3}, cfg.CipherSuites)
	assert.Equal(t, 5*time.Second, cfg.Timeout)

	cfg, err = resolve(t, []string{"--host", "flag-host", "--cipher-suites", "17", "--timeout", "1s"}, base, nil)
	require.NoError(t, err)
	assert.Equal(t, "flag-host", cfg.Address)
	assert.Equal(t, []uint8{17}, cfg.CipherSuites)
	assert.Equal(t, time.Second, cfg.Timeout)
}

// TestResolvePasswordFileFlag covers a password file named by flag. The flag
// conflicts with the password variable.
func TestResolvePasswordFileFlag(t *testing.T) {
	t.Parallel()

	_, err := resolve(t, []string{"--password-file", "/pw", "--username", "u"}, base, map[string]string{"/pw": "x"})
	require.ErrorIs(t, err, config.ErrInvalidSetting)
	assert.Contains(t, err.Error(), "both")
}

// TestResolveInvalidFlags covers flag values that fail validation. The error
// names each one.
func TestResolveInvalidFlags(t *testing.T) {
	t.Parallel()

	for flag, args := range map[string][]string{
		FlagCipherSuites: {"--cipher-suites", "1"},
		FlagTimeout:      {"--timeout", "-1s"},
	} {
		_, err := resolve(t, args, base, nil)
		require.ErrorIs(t, err, config.ErrInvalidSetting)
		assert.Contains(t, err.Error(), "--"+flag)
	}

	_, err := resolve(t, nil, map[string]string{config.EnvBMCTimeout: "soon"}, nil)
	require.ErrorIs(t, err, config.ErrInvalidSetting)
}

// TestBind covers the flag names and defaults shown in help.
func TestBind(t *testing.T) {
	t.Parallel()

	set := pflag.NewFlagSet("probe", pflag.ContinueOnError)
	(&BMC{}).Bind(set)

	for _, name := range []string{FlagHost, FlagUsername, FlagPasswordFile, FlagCipherSuites, FlagTimeout} {
		require.NotNil(t, set.Lookup(name), name)
	}

	assert.Equal(t, config.DefaultCipherSuites, set.Lookup(FlagCipherSuites).DefValue)
	assert.Equal(t, config.DefaultTimeout.String(), set.Lookup(FlagTimeout).DefValue)
}
