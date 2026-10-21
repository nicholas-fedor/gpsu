// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package options

import (
	"io/fs"
	"maps"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// resolveWith parses args into a fresh command with the BMC flags and
// resolves them against env and files.
//
// Parameters:
//   - t: the test.
//   - args: the command-line flags.
//   - env: the environment.
//   - files: the readable files and their contents.
//
// Returns:
//   - lanplus.Config: the resolved settings.
//   - error: the resolution error.
func resolveWith(t *testing.T, args []string, env, files map[string]string) (lanplus.Config, error) {
	t.Helper()

	command := &cobra.Command{Use: "probe"}

	var flags BMCFlags

	BindBMC(command, &flags)
	require.NoError(t, command.ParseFlags(args))

	lookupEnv := func(key string) (string, bool) {
		value, ok := env[key]

		return value, ok
	}

	readFile := func(name string) ([]byte, error) {
		contents, ok := files[name]
		if !ok {
			return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
		}

		return []byte(contents), nil
	}

	return ResolveBMC(command.Flags(), lookupEnv, readFile)
}

// TestResolveBMC covers precedence (flag over environment over default) and
// both password sources.
func TestResolveBMC(t *testing.T) {
	t.Parallel()

	files := map[string]string{"/run/secrets/idrac": "calvin\n"}

	bmc, err := resolveWith(t,
		[]string{"--host", "flag-host", "--password-file", "/run/secrets/idrac", "--cipher-suites", "3"},
		map[string]string{EnvBMCHost: "env-host", EnvBMCUsername: "gpsu", EnvBMCTimeout: "5s"},
		files)
	require.NoError(t, err)

	assert.Equal(t, lanplus.Config{
		Address:      "flag-host",
		Username:     "gpsu",
		Password:     secret.Secret("calvin"),
		BMCKey:       "",
		CipherSuites: []uint8{3},
		Timeout:      5 * time.Second,
		Retries:      0,
		Privilege:    0,
	}, bmc)

	bmc, err = resolveWith(t, nil,
		map[string]string{EnvBMCHost: "env-host", EnvBMCUsername: "gpsu", EnvBMCPassword: "direct"}, nil)
	require.NoError(t, err)

	assert.Equal(t, "env-host", bmc.Address)
	assert.Equal(t, "direct", bmc.Password.Reveal())
	assert.Equal(t, []uint8{17, 3}, bmc.CipherSuites)
	assert.Equal(t, defaultTimeout, bmc.Timeout)
}

// TestResolveBMCErrors covers every invalid setting, each of which must exit
// with code 2 and name its source.
func TestResolveBMCErrors(t *testing.T) {
	t.Parallel()

	base := map[string]string{EnvBMCHost: "idrac", EnvBMCUsername: "gpsu", EnvBMCPassword: "calvin"}

	with := func(changes map[string]string, drop ...string) map[string]string {
		env := maps.Clone(base)
		maps.Copy(env, changes)

		for _, key := range drop {
			delete(env, key)
		}

		return env
	}

	tests := []struct {
		env   map[string]string
		files map[string]string
		name  string
		want  string
		args  []string
	}{
		{name: "no host", env: with(nil, EnvBMCHost), want: "BMC host"},
		{name: "no user", env: with(nil, EnvBMCUsername), want: "BMC user name"},
		{name: "no password", env: with(nil, EnvBMCPassword), want: "BMC password"},
		{
			name: "two passwords", env: with(map[string]string{EnvBMCPasswordFile: "/pw"}),
			files: map[string]string{"/pw": "x"}, want: "both",
		},
		{name: "missing file", env: with(map[string]string{EnvBMCPasswordFile: "/pw"}, EnvBMCPassword), want: "/pw"},
		{
			name: "empty file", env: with(map[string]string{EnvBMCPasswordFile: "/pw"}, EnvBMCPassword),
			files: map[string]string{"/pw": "\n"}, want: "empty",
		},
		{name: "bad suite", env: with(map[string]string{EnvBMCCipherSuites: "17,1"}), want: "$GPSU_BMC_CIPHER_SUITES"},
		{name: "bad timeout", args: []string{"--timeout", "0s"}, env: base, want: "--timeout"},
		{name: "bad env timeout", env: with(map[string]string{EnvBMCTimeout: "soon"}), want: "$GPSU_BMC_TIMEOUT"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := resolveWith(t, test.args, test.env, test.files)
			require.ErrorIs(t, err, ErrInvalidSetting)
			assert.Contains(t, err.Error(), test.want)
		})
	}
}

// TestParseSuites covers the accepted suites, order, and spacing.
func TestParseSuites(t *testing.T) {
	t.Parallel()

	suites, err := parseSuites(" 3, 17 ")
	require.NoError(t, err)
	assert.Equal(t, []uint8{3, 17}, suites)

	_, err = parseSuites("")
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrInvalidSetting, "the caller adds the sentinel and the source")
}
