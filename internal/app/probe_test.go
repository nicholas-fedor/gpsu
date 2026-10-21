// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/rmcpplus"
)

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
// and fake BMC, with the password read from a file, and checks the session is
// closed afterwards.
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

// TestProbeExitCodes covers the two failure codes: 2 for a missing setting,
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
