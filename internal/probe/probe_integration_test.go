// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package probe_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
	"github.com/nicholas-fedor/gpsu/internal/probe"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// start runs a fake BMC with one administrator until the test ends.
//
// Parameters:
//   - t: the test.
//   - power: the DCMI power reading, or nil for a BMC without DCMI.
//
// Returns:
//   - *fakebmc.Server: the fake BMC.
//   - lanplus.Config: a configuration that logs in to it.
func start(t *testing.T, power *dcmi.PowerReading) (*fakebmc.Server, lanplus.Config) {
	t.Helper()

	server, err := fakebmc.Start(fakebmc.Config{
		Power:   power,
		Sensors: fakebmc.R730xdSensors(),
		Users:   []fakebmc.User{{Name: "gpsu", Password: "calvin", Privilege: ipmi.PrivilegeAdministrator}},
	})
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, server.Close()) })

	return server, lanplus.Config{
		Address: server.Addr(), Username: "gpsu", Password: secret.Secret("calvin"), BMCKey: "",
		CipherSuites: nil, Timeout: 0, Retries: 0, Privilege: 0,
	}
}

// TestProbe covers a full probe. It checks the session, the device, and every
// sensor with its converted reading. It also checks the power reading and that
// the session is closed afterwards.
func TestProbe(t *testing.T) {
	t.Parallel()

	server, cfg := start(t, fakebmc.R730xdPowerReading())
	server.SetReading(fakebmc.R730xdExhaust, 0, true)

	report, err := probe.New().Probe(t.Context(), cfg)
	require.NoError(t, err)

	assert.Equal(t, cfg.Address, report.Address)
	assert.Equal(t, uint8(17), report.CipherSuite)
	assert.Equal(t, ipmi.PrivilegeAdministrator, report.Privilege)
	assert.Equal(t, ipmi.ManufacturerDell, report.Device.ManufacturerID)
	assert.Equal(t, fakebmc.R730xdPowerReading(), report.Power)
	assert.Equal(t, new(true), report.PCIeCooling, "an iDRAC starts with the cooling response on")
	require.Len(t, report.Sensors, len(fakebmc.R730xdSensors()))

	assert.Equal(t, probe.Sensor{
		Name: "Exhaust Temp", Value: 0, Number: fakebmc.R730xdExhaust, Entity: sdr.EntitySystemBoard,
		Instance: 1, Unit: sdr.UnitCelsius, Type: sdr.SensorTemperature, Valid: false,
	}, report.Sensors[0], "an unavailable reading is reported, not dropped")
	assert.Equal(t, probe.Sensor{
		Name: "Temp", Value: 40, Number: fakebmc.R730xdCPU1, Entity: sdr.EntityProcessor,
		Instance: 1, Unit: sdr.UnitCelsius, Type: sdr.SensorTemperature, Valid: true,
	}, report.Sensors[2])
	assert.Zero(t, server.ActiveSessions())
}

// TestProbeWithoutDCMI covers a BMC that refuses DCMI: the probe succeeds
// without a power reading.
func TestProbeWithoutDCMI(t *testing.T) {
	t.Parallel()

	_, cfg := start(t, nil)

	report, err := probe.New().Probe(t.Context(), cfg)
	require.NoError(t, err)
	assert.Nil(t, report.Power)
}

// TestProbeWithoutDellCommands covers a BMC that refuses Dell's commands.
// The probe succeeds without the PCIe cooling response.
func TestProbeWithoutDellCommands(t *testing.T) {
	t.Parallel()

	server, err := fakebmc.Start(fakebmc.Config{
		Sensors: fakebmc.R730xdSensors(), RejectDellCommands: true,
		Users: []fakebmc.User{{Name: "gpsu", Password: "calvin", Privilege: ipmi.PrivilegeAdministrator}},
	})
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, server.Close()) })

	_, cfg := start(t, nil)
	cfg.Address = server.Addr()

	report, err := probe.New().Probe(t.Context(), cfg)
	require.NoError(t, err)
	assert.Nil(t, report.PCIeCooling)
}

// TestProbeLoginFailure covers a wrong password. It fails before reading
// anything.
func TestProbeLoginFailure(t *testing.T) {
	t.Parallel()

	_, cfg := start(t, nil)
	cfg.Password = secret.Secret("wrong")

	_, err := probe.New().Probe(t.Context(), cfg)
	require.ErrorIs(t, err, lanplus.ErrAuthentication)
}
