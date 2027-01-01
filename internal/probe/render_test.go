// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package probe

import (
	"bytes"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
)

// iDRAC8 is a report shaped like an iDRAC8 on firmware 2.86. It has no
// sensors or power reading.
var iDRAC8 = Report{
	Power:   nil,
	Address: "idrac.example",
	Sensors: nil,
	Device: ipmi.DeviceID{
		AuxiliaryFirmware: nil, ManufacturerID: ipmi.ManufacturerDell, ProductID: 0x0100, DeviceID: 0x20,
		DeviceRevision: 1, FirmwareMajor: 2, FirmwareMinor: 0x86, IPMIVersion: 0x02, AdditionalSupport: 0,
		ProvidesDeviceSDRs: true, Updating: false,
	},
	CipherSuite: 17,
	Privilege:   ipmi.PrivilegeAdministrator,
}

// TestRenderDevice covers the device lines on their own.
func TestRenderDevice(t *testing.T) {
	t.Parallel()

	assert.Equal(t, `BMC           idrac.example
Session       cipher suite 17, administrator privilege
Manufacturer  Dell Inc. (674)
Product ID    256 (0x0100)
Device ID     32, revision 1
Firmware      2.86
IPMI version  2.0
Device SDRs   true
`, Render(iDRAC8))
}

// TestRenderSensorsAndPower covers the sensor table, an unavailable reading,
// and both power states.
func TestRenderSensorsAndPower(t *testing.T) {
	t.Parallel()

	report := iDRAC8
	report.Power = &dcmi.PowerReading{
		Period: time.Hour, Timestamp: 0, Current: 112, Minimum: 98, Maximum: 180, Average: 115, Active: true,
	}
	report.Sensors = []Sensor{
		{
			Name: "Inlet Temp", Value: 22, Number: 0x04, Entity: sdr.EntitySystemBoard, Instance: 1,
			Unit: sdr.UnitCelsius, Valid: true,
		},
		{Name: "Fan1 RPM", Value: 0, Number: 0x30, Entity: sdr.EntityFan, Instance: 1, Unit: sdr.UnitRPM, Valid: false},
	}

	report.PCIeCooling = new(false)

	assert.Equal(t, Render(iDRAC8)+`DCMI power    112 W now, 115 W average over 1h0m0s
PCIe cooling  disabled

Number  Name        Entity  Reading
0x04    Inlet Temp  7.1     22 degrees C
0x30    Fan1 RPM    29.1    unavailable
`, Render(report))

	report.Power.Active = false
	assert.Contains(t, Render(report), "DCMI power    no measurement available\n")
}

// TestRenderUnknownManufacturer covers a BMC from a vendor gpsu has no name
// for.
func TestRenderUnknownManufacturer(t *testing.T) {
	t.Parallel()

	report := iDRAC8
	report.Device.ManufacturerID = 7154

	assert.Contains(t, Render(report), "Manufacturer  7154\n")
}

// TestWrite covers the rendered report reaching the stream. It also covers a
// broken stream being reported.
func TestWrite(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	require.NoError(t, Write(&out, iDRAC8))
	assert.Equal(t, Render(iDRAC8), out.String())
	require.Error(t, Write(failingWriter{}, iDRAC8))
}

// failingWriter rejects every write.
type failingWriter struct{}

// Write fails without writing.
//
// Parameters:
//   - p: ignored bytes.
//
// Returns:
//   - int: always 0.
//   - error: always io.ErrClosedPipe.
func (failingWriter) Write(_ []byte) (int, error) {
	return 0, io.ErrClosedPipe
}
