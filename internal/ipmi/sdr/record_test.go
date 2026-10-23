// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package sdr

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sampleSensor is a Full Sensor Record with every field set. Its 10-bit
// factors and its exponents include negative values. A round trip then
// exercises each sign extension.
var sampleSensor = FullSensor{
	Name: "Inlet Temp",
	Thresholds: Thresholds{
		Readable: 0x3F, UpperNonRecoverable: 47, UpperCritical: 42, UpperNonCritical: 38,
		LowerNonRecoverable: 1, LowerCritical: 3, LowerNonCritical: 8,
	},
	Factors: Factors{
		M: -300, B: 511, RExp: -2, BExp: 7, Format: FormatTwosComplement, Linearization: LinearSqrt,
	},
	RecordID: 0x0042, OwnerID: 0x20, OwnerLUN: 0x00, Number: 0x04,
	Entity: EntitySystemBoard, EntityInstance: 1, Type: SensorTemperature, EventReadingType: 0x01,
	Unit: UnitCelsius, ModifierUnit: UnitUnspecified, Percentage: true,
}

// TestFullSensorRoundTrip covers every field through Marshal and
// ParseFullSensor. It includes the header Marshal writes.
func TestFullSensorRoundTrip(t *testing.T) {
	t.Parallel()

	record := sampleSensor.Marshal()

	header, err := ParseHeader(record)
	require.NoError(t, err)
	assert.Equal(t, Header{RecordID: 0x0042, Version: Version, Type: TypeFullSensor, Length: uint8(len(record) - HeaderLength)}, header)

	parsed, err := ParseFullSensor(record)
	require.NoError(t, err)
	assert.Equal(t, sampleSensor, parsed)
}

// TestFullSensorLongName covers the 31-character limit of the type/length
// byte. IPMI v2.0 rev 1.1 §43.15.
func TestFullSensorLongName(t *testing.T) {
	t.Parallel()

	sensor := sampleSensor
	sensor.Name = strings.Repeat("x", 40)

	parsed, err := ParseFullSensor(sensor.Marshal())
	require.NoError(t, err)
	assert.Len(t, parsed.Name, idLengthMask)
}

// TestParseRejects covers records the parser must refuse.
func TestParseRejects(t *testing.T) {
	t.Parallel()

	_, err := ParseHeader([]byte{1, 2, 3})
	require.ErrorIs(t, err, ErrMalformedRecord)

	compact := sampleSensor.Marshal()
	compact[offsetType] = byte(TypeCompactSensor)

	_, err = ParseFullSensor(compact)
	require.ErrorIs(t, err, ErrMalformedRecord)

	_, err = ParseFullSensor(sampleSensor.Marshal()[:fullMinLength-1])
	require.ErrorIs(t, err, ErrMalformedRecord)
}

// TestSignExtension covers the signed 10-bit and 4-bit fields at their limits.
func TestSignExtension(t *testing.T) {
	t.Parallel()

	assert.Equal(t, int16(511), tenBit(0xFF, 0x40))
	assert.Equal(t, int16(-512), tenBit(0x00, 0x80))
	assert.Equal(t, int16(-1), tenBit(0xFF, 0xC0))
	assert.Equal(t, int8(7), signedNibble(0x07))
	assert.Equal(t, int8(-8), signedNibble(0x08))
	assert.Equal(t, int8(-1), signedNibble(0xFF))
}

// TestParseIDEncodings covers 8-bit ASCII, trailing padding, and an encoding
// gpsu shows in hex.
func TestParseIDEncodings(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "Fan1 RPM", parseID(0xC0|10, []byte("Fan1 RPM\x00\x00")))
	assert.Equal(t, "ABCD", parseID(0x80|2, []byte{0xAB, 0xCD}))
	assert.Empty(t, parseID(0xC0, nil))
}
