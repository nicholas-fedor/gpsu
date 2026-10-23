// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/rmcpplus"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/version"
)

// errBoom is a generic failure for exit code mapping.
var errBoom = errors.New("boom")

// TestCodeFor checks the exit code contract: 2 for invalid settings, 1 for
// everything else.
func TestCodeFor(t *testing.T) {
	t.Parallel()

	tests := []struct {
		err  error
		name string
		want int
	}{
		{name: "invalid setting", err: config.ErrInvalidSetting, want: exitInvalidSetting},
		{
			name: "wrapped invalid setting",
			err:  fmt.Errorf("interval: %w", config.ErrInvalidSetting),
			want: exitInvalidSetting,
		},
		{name: "other failure", err: errBoom, want: exitFailure},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, test.want, codeFor(test.err))
		})
	}
}

// TestRun checks one invocation end to end through the command tree. It
// passes explicit arguments so the test binary's flags never reach cobra.
func TestRun(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		wantStdout string
		wantStderr string
		args       []string
		wantCode   int
	}{
		{
			name:       "version",
			args:       []string{"version"},
			wantCode:   exitOK,
			wantStdout: version.Name + " ",
		},
		{
			name:       "no arguments prints help",
			args:       nil,
			wantCode:   exitOK,
			wantStdout: "Usage:",
		},
		{
			name:       "unknown command fails",
			args:       []string{"nope"},
			wantCode:   exitFailure,
			wantStderr: "unknown command",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var stdout, stderr bytes.Buffer

			code := execute(t.Context(), test.args, Output{Stdout: &stdout, Stderr: &stderr}, noEnv)

			assert.Equal(t, test.wantCode, code)
			assert.Contains(t, stdout.String(), test.wantStdout)
			assert.Contains(t, stderr.String(), test.wantStderr)
		})
	}
}

// noEnv is an empty environment. Tests use it to never read the real one.
//
// Parameters:
//   - key: unused.
//
// Returns:
//   - string: always empty.
//   - bool: always false.
func noEnv(_ string) (string, bool) {
	return "", false
}

// startBMC runs a fake BMC with one administrator until the test ends.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *fakebmc.Server: the running fake BMC.
func startBMC(t *testing.T) *fakebmc.Server {
	t.Helper()

	server, err := fakebmc.Start(fakebmc.Config{
		Handler: nil, ListenAddress: "", BMCKey: "",
		Users:  []fakebmc.User{{Name: "gpsu", Password: "calvin", Privilege: ipmi.PrivilegeAdministrator}},
		Suites: nil, GUID: [rmcpplus.GUIDLength]byte{}, DisableRMCPPlus: false,
		Power: fakebmc.R730xdPowerReading(), Sensors: fakebmc.R730xdSensors(),
	})
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, server.Close()) })

	return server
}

// TestProbeEndToEnd covers gpsu probe through the real command tree, session,
// and fake BMC. The password is read from a file. The test checks that the
// session is closed afterwards.
func TestProbeEndToEnd(t *testing.T) {
	t.Parallel()

	server := startBMC(t)

	passwordFile := filepath.Join(t.TempDir(), "password")
	require.NoError(t, os.WriteFile(passwordFile, []byte("calvin\n"), 0o600))

	var stdout, stderr bytes.Buffer

	code := execute(t.Context(),
		[]string{"probe", "--host", server.Addr(), "--username", "gpsu", "--password-file", passwordFile},
		Output{Stdout: &stdout, Stderr: &stderr}, noEnv)

	require.Equal(t, exitOK, code, stderr.String())
	assert.Contains(t, stdout.String(), "Manufacturer  Dell Inc. (674)")
	assert.Contains(t, stdout.String(), "Firmware      2.86")
	assert.Contains(t, stdout.String(), "Session       cipher suite 17, administrator privilege")
	assert.Contains(t, stdout.String(), "DCMI power    112 W now, 115 W average over 1h0m0s")
	assert.Contains(t, stdout.String(), "0x0E    Temp             3.1     40 degrees C")
	assert.Contains(t, stdout.String(), "0x30    Fan1 RPM         29.1    3600 RPM")
	assert.Contains(t, stdout.String(), "0x77    Pwr Consumption  7.1     112 Watts")
	assert.Zero(t, server.ActiveSessions())
}

// TestProbeExitCodes covers the two failure codes: 2 for a missing setting
// and 1 for a wrong password.
func TestProbeExitCodes(t *testing.T) {
	t.Parallel()

	server := startBMC(t)

	var stdout, stderr bytes.Buffer

	code := execute(t.Context(), []string{"probe", "--username", "gpsu"}, Output{Stdout: &stdout, Stderr: &stderr}, noEnv)
	assert.Equal(t, exitInvalidSetting, code)

	wrong := func(key string) (string, bool) {
		return map[string]string{"GPSU_BMC_PASSWORD": "wrong"}[key], key == "GPSU_BMC_PASSWORD"
	}

	code = execute(t.Context(),
		[]string{"probe", "--host", server.Addr(), "--username", "gpsu", "--timeout", "200ms"},
		Output{Stdout: &stdout, Stderr: &stderr}, wrong)
	assert.Equal(t, exitFailure, code)
	assert.Contains(t, stderr.String(), "authentication failed")
}

// TestHandoffEndToEnd covers gpsu handoff through the real command tree and
// fake BMC: fans held manually are given back to the iDRAC.
func TestHandoffEndToEnd(t *testing.T) {
	t.Parallel()

	server := startBMC(t)
	env := func(key string) (string, bool) {
		return map[string]string{"GPSU_BMC_PASSWORD": "calvin"}[key], key == "GPSU_BMC_PASSWORD"
	}

	var stdout, stderr bytes.Buffer

	code := execute(t.Context(),
		[]string{"handoff", "--host", server.Addr(), "--username", "gpsu"},
		Output{Stdout: &stdout, Stderr: &stderr}, env)

	require.Equal(t, exitOK, code, stderr.String())
	assert.Contains(t, stdout.String(), "controls the fans again")
	assert.False(t, server.Fans().Manual)
}

// TestServeEndToEnd covers gpsu serve through the real command tree, a lanplus
// session, and a fake BMC. The fans are taken over. On stop, they are handed
// back and the session is closed before execute returns.
func TestServeEndToEnd(t *testing.T) {
	t.Parallel()

	server := startBMC(t)
	dir := t.TempDir()
	passwordFile := filepath.Join(dir, "password")
	configFile := filepath.Join(dir, "config.yaml")

	require.NoError(t, os.WriteFile(passwordFile, []byte("calvin\n"), 0o600))
	require.NoError(t, os.WriteFile(configFile, []byte(`metrics:
  listen: 127.0.0.1:0
store:
  path: `+filepath.Join(dir, "gpsu.db")+`
servers:
  - name: r730xd
    host: `+server.Addr()+`
    username: gpsu
    passwordFile: `+passwordFile+`
    template: r730xd-legacy
    interval: 1h
`), 0o600))

	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan int, 1)

	var stdout, stderr bytes.Buffer

	go func() {
		result <- execute(ctx, []string{"serve", "--config", configFile}, Output{Stdout: &stdout, Stderr: &stderr}, noEnv)
	}()

	require.Eventually(t, func() bool { return server.Fans().Manual }, 10*time.Second, 5*time.Millisecond)

	cancel()
	require.Equal(t, exitOK, <-result, stderr.String())
	assert.False(t, server.Fans().Manual)
	assert.Zero(t, server.ActiveSessions())
	assert.Contains(t, stderr.String(), "INF Fan control handed back on stop server=r730xd")
}

// TestServeExitCodes covers invalid settings exiting with code 2 before
// anything runs: a log level and a missing configuration file.
func TestServeExitCodes(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer

	badLevel := func(key string) (string, bool) {
		return map[string]string{"GPSU_LOG_LEVEL": "loud"}[key], key == "GPSU_LOG_LEVEL"
	}

	code := execute(t.Context(), []string{"serve"}, Output{Stdout: &stdout, Stderr: &stderr}, badLevel)
	assert.Equal(t, exitInvalidSetting, code)
	assert.Contains(t, stderr.String(), "GPSU_LOG_LEVEL")

	code = execute(t.Context(), []string{"serve", "--config", filepath.Join(t.TempDir(), "missing.yaml")},
		Output{Stdout: &stdout, Stderr: &stderr}, noEnv)
	assert.Equal(t, exitInvalidSetting, code)
	assert.Contains(t, stderr.String(), "does not exist")
}
