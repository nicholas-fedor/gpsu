// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package probe

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/cmd/options"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
)

// errRefused stands in for a failed login.
var errRefused = errors.New("refused")

// fakeProber returns a fixed report or error and records the BMC it got.
type fakeProber struct {
	// err is returned when set.
	err error

	// got is the BMC the command resolved.
	got options.BMC

	// report is returned when err is nil.
	report Report
}

// Probe records bmc and returns the configured result.
//
// Parameters:
//   - ctx: unused.
//   - bmc: the BMC to record.
//
// Returns:
//   - Report: the configured report.
//   - error: the configured error.
func (p *fakeProber) Probe(_ context.Context, bmc options.BMC) (Report, error) {
	p.got = bmc

	return p.report, p.err
}

// env is the environment the command tests resolve against.
//
// Parameters:
//   - key: the variable name.
//
// Returns:
//   - string: the value.
//   - bool: whether it is set.
func env(key string) (string, bool) {
	value, ok := map[string]string{
		options.EnvBMCHost:     "idrac.example",
		options.EnvBMCUsername: "gpsu",
		options.EnvBMCPassword: "calvin",
	}[key]

	return value, ok
}

// iDRAC8 is a report shaped like an iDRAC8 on firmware 2.86.
var iDRAC8 = Report{
	Address:     "idrac.example",
	CipherSuite: 17,
	Privilege:   ipmi.PrivilegeAdministrator,
	Device: ipmi.DeviceID{
		AuxiliaryFirmware: nil, ManufacturerID: ipmi.ManufacturerDell, ProductID: 0x0100, DeviceID: 0x20,
		DeviceRevision: 1, FirmwareMajor: 2, FirmwareMinor: 0x86, IPMIVersion: 0x02, AdditionalSupport: 0,
		ProvidesDeviceSDRs: true, Updating: false,
	},
}

// TestProbeCommand covers the resolved settings reaching the prober and the
// report reaching stdout.
func TestProbeCommand(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	prober := &fakeProber{err: nil, got: options.BMC{}, report: iDRAC8}
	command := NewCommand(t.Context(), &out, prober, env, nil)
	command.SetArgs([]string{"--host", "other.example"})

	require.NoError(t, command.ExecuteContext(t.Context()))

	assert.Equal(t, "other.example", prober.got.Address)
	assert.Equal(t, `BMC           idrac.example
Session       cipher suite 17, administrator privilege
Manufacturer  Dell Inc. (674)
Product ID    256 (0x0100)
Device ID     32, revision 1
Firmware      2.86
IPMI version  2.0
Device SDRs   true
`, out.String())
}

// TestProbeCommandErrors covers an invalid setting, which never reaches the
// prober, and a failed probe, which names the BMC.
func TestProbeCommandErrors(t *testing.T) {
	t.Parallel()

	prober := &fakeProber{err: errRefused, got: options.BMC{}, report: Report{}}

	command := NewCommand(t.Context(), &bytes.Buffer{}, prober, env, nil)
	command.SetArgs([]string{"--timeout", "-1s"})
	command.SilenceErrors, command.SilenceUsage = true, true
	require.ErrorIs(t, command.ExecuteContext(t.Context()), options.ErrInvalidSetting)
	assert.Empty(t, prober.got.Address)

	command = NewCommand(t.Context(), &bytes.Buffer{}, prober, env, nil)
	command.SetArgs(nil)
	command.SilenceErrors, command.SilenceUsage = true, true

	err := command.ExecuteContext(t.Context())
	require.ErrorIs(t, err, errRefused)
	assert.Contains(t, err.Error(), "probe idrac.example")
}

// TestFormatUnknownManufacturer covers a BMC from a vendor gpsu has no name
// for.
func TestFormatUnknownManufacturer(t *testing.T) {
	t.Parallel()

	report := iDRAC8
	report.Device.ManufacturerID = 7154

	assert.Contains(t, Format(report), "Manufacturer  7154\n")
}

// TestFormatSensorsAndPower covers the sensor table, an unavailable reading,
// and both power states.
func TestFormatSensorsAndPower(t *testing.T) {
	t.Parallel()

	report := iDRAC8
	report.Power = &dcmi.PowerReading{
		Period: time.Hour, Timestamp: 0, Current: 112, Minimum: 98, Maximum: 180, Average: 115, Active: true,
	}
	report.Sensors = []SensorReport{
		{Name: "Inlet Temp", Value: 22, Number: 0x04, Entity: sdr.EntitySystemBoard, Instance: 1, Unit: sdr.UnitCelsius, Valid: true},
		{Name: "Fan1 RPM", Value: 0, Number: 0x30, Entity: sdr.EntityFan, Instance: 1, Unit: sdr.UnitRPM, Valid: false},
	}

	assert.Equal(t, `BMC           idrac.example
Session       cipher suite 17, administrator privilege
Manufacturer  Dell Inc. (674)
Product ID    256 (0x0100)
Device ID     32, revision 1
Firmware      2.86
IPMI version  2.0
Device SDRs   true
DCMI power    112 W now, 115 W average over 1h0m0s

Number  Name        Entity  Reading
0x04    Inlet Temp  7.1     22 degrees C
0x30    Fan1 RPM    29.1    unavailable
`, Format(report))

	report.Power.Active = false
	assert.Contains(t, Format(report), "DCMI power    no measurement available\n")
}
