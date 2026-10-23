// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"io/fs"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// envOf returns a lookup function over a fixed environment.
//
// Parameters:
//   - env: the variables.
//
// Returns:
//   - LookupEnv: the lookup function.
func envOf(env map[string]string) LookupEnv {
	return func(key string) (string, bool) {
		value, ok := env[key]

		return value, ok
	}
}

// filesOf returns a read function over fixed files. It fails like
// [os.ReadFile] for any other name.
//
// Parameters:
//   - files: the file names and contents.
//
// Returns:
//   - ReadFile: the read function.
func filesOf(files map[string]string) ReadFile {
	return func(name string) ([]byte, error) {
		contents, ok := files[name]
		if !ok {
			return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
		}

		return []byte(contents), nil
	}
}

// TestLoadBMCDefaults covers an empty environment. Only the defaults are set.
func TestLoadBMCDefaults(t *testing.T) {
	t.Parallel()

	bmc, err := LoadBMC(envOf(nil))
	require.NoError(t, err)

	assert.Equal(t, BMC{
		Host: "", Username: "", Password: "", PasswordFile: "", CipherSuites: []uint8{17, 3}, Timeout: DefaultTimeout,
	}, bmc)
}

// TestLoadBMCEnvironment covers every variable.
func TestLoadBMCEnvironment(t *testing.T) {
	t.Parallel()

	bmc, err := LoadBMC(envOf(map[string]string{
		EnvBMCHost: "idrac", EnvBMCUsername: "gpsu", EnvBMCPassword: "calvin", EnvBMCPasswordFile: "/pw",
		EnvBMCCipherSuites: "3", EnvBMCTimeout: "5s",
	}))
	require.NoError(t, err)

	assert.Equal(t, BMC{
		Host: "idrac", Username: "gpsu", Password: "calvin", PasswordFile: "/pw",
		CipherSuites: []uint8{3}, Timeout: 5 * time.Second,
	}, bmc)
}

// TestLoadBMCInvalid covers variables that do not parse. The error names each
// one.
func TestLoadBMCInvalid(t *testing.T) {
	t.Parallel()

	for env, value := range map[string]string{EnvBMCCipherSuites: "17,1", EnvBMCTimeout: "soon"} {
		_, err := LoadBMC(envOf(map[string]string{env: value}))
		require.ErrorIs(t, err, ErrInvalidSetting)
		assert.Contains(t, err.Error(), "$"+env)
	}
}

// TestSession covers both password sources and the resulting session
// configuration.
func TestSession(t *testing.T) {
	t.Parallel()

	bmc := BMC{
		Host: "idrac", Username: "gpsu", Password: "", PasswordFile: "/pw",
		CipherSuites: []uint8{17}, Timeout: time.Second,
	}

	files := map[string]string{"/pw": "calvin\r\n"}

	cfg, err := bmc.Session(filesOf(files))
	require.NoError(t, err)

	password := cfg.Password
	cfg.Password = nil

	assert.Equal(t, lanplus.Config{
		Address: "idrac", Username: "gpsu", Password: nil, BMCKey: "",
		CipherSuites: []uint8{17}, Timeout: time.Second, Retries: 0, Privilege: 0,
	}, cfg)
	assert.Equal(t, secret.Secret("calvin"), resolved(t, password))

	files["/pw"] = "rotated\n"
	assert.Equal(t, secret.Secret("rotated"), resolved(t, password), "each login reads the file again")

	bmc.Password, bmc.PasswordFile = "direct", ""

	cfg, err = bmc.Session(filesOf(nil))
	require.NoError(t, err)
	assert.Equal(t, secret.Secret("direct"), resolved(t, cfg.Password))
}

// TestSessionInvalid covers every setting that fails validation.
func TestSessionInvalid(t *testing.T) {
	t.Parallel()

	valid := BMC{
		Host: "idrac", Username: "gpsu", Password: "calvin", PasswordFile: "",
		CipherSuites: []uint8{17}, Timeout: time.Second,
	}

	tests := map[string]struct {
		change func(*BMC)
		files  map[string]string
		want   string
	}{
		"no host":       {change: func(b *BMC) { b.Host = "" }, want: "BMC host"},
		"no user":       {change: func(b *BMC) { b.Username = "" }, want: "BMC user name"},
		"no password":   {change: func(b *BMC) { b.Password = "" }, want: "BMC password"},
		"two passwords": {change: func(b *BMC) { b.PasswordFile = "/pw" }, want: "both"},
		"missing file": {
			change: func(b *BMC) { b.Password, b.PasswordFile = "", "/pw" },
			want:   "/pw",
		},
		"empty file": {
			change: func(b *BMC) { b.Password, b.PasswordFile = "", "/pw" },
			files:  map[string]string{"/pw": "\n"}, want: "empty",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			bmc := valid
			test.change(&bmc)

			_, err := bmc.Session(filesOf(test.files))
			require.ErrorIs(t, err, ErrInvalidSetting)
			assert.Contains(t, err.Error(), test.want)
		})
	}
}

// TestParseCipherSuites covers order, spacing, and an empty list.
func TestParseCipherSuites(t *testing.T) {
	t.Parallel()

	suites, err := ParseCipherSuites(" 3, 17 ")
	require.NoError(t, err)
	assert.Equal(t, []uint8{3, 17}, suites)

	_, err = ParseCipherSuites("")
	require.ErrorIs(t, err, ErrInvalidSetting)
}

// resolved resolves a password for a test.
//
// Parameters:
//   - t: the test.
//   - password: the password's source.
//
// Returns:
//   - secret.Secret: the password.
func resolved(t *testing.T, password lanplus.Credential) secret.Secret {
	t.Helper()

	value, err := password.Resolve(t.Context())
	require.NoError(t, err)

	return value
}
