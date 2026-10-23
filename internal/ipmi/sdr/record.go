// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package sdr

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

// Header is the five bytes that open every SDR. IPMI v2.0 rev 1.1 §43,
// Table 43-1, bytes 1 to 5.
type Header struct {
	// RecordID is the record's ID in the repository.
	RecordID uint16

	// Version is the SDR version. It is 51h for IPMI v1.5 and v2.0.
	Version uint8

	// Type is the record type such as [TypeFullSensor].
	Type RecordType

	// Length is the number of record bytes after the header.
	Length uint8
}

// RecordType is an SDR record type number. IPMI v2.0 rev 1.1 §43,
// Table 43-1.
type RecordType uint8

// FullSensor is a Full Sensor Record. It describes one sensor and how to
// convert its raw readings. IPMI v2.0 rev 1.1 §43.1, Table 43-1.
type FullSensor struct {
	// Name is the sensor ID string such as "Inlet Temp".
	Name string

	// Thresholds are the sensor's raw thresholds.
	Thresholds Thresholds

	// Factors convert raw readings to units.
	Factors Factors

	// RecordID is the record's ID in the repository.
	RecordID uint16

	// OwnerID is the sensor owner's slave address or software ID byte.
	OwnerID uint8

	// OwnerLUN is the sensor owner's channel and LUN byte.
	OwnerLUN uint8

	// Number is the sensor number that Get Sensor Reading takes.
	Number uint8

	// Entity is the monitored entity.
	Entity EntityID

	// EntityInstance is the entity instance such as 1 for the first CPU.
	EntityInstance uint8

	// Type is the sensor type.
	Type SensorType

	// EventReadingType is the event/reading type code. 01h is a threshold
	// sensor.
	EventReadingType uint8

	// Unit is the base unit.
	Unit Unit

	// ModifierUnit is the modifier unit, or [UnitUnspecified].
	ModifierUnit Unit

	// Percentage reports a reading expressed as a percentage.
	Percentage bool
}

// Thresholds are a threshold sensor's raw thresholds. Each is valid when the
// readable mask says so. IPMI v2.0 rev 1.1 Table 43-1, bytes 20 and 37 to 42.
type Thresholds struct {
	// Readable is the readable threshold mask: bit 5 upper non-recoverable to
	// bit 0 lower non-critical.
	Readable uint8

	// UpperNonRecoverable is the raw upper non-recoverable threshold.
	UpperNonRecoverable uint8

	// UpperCritical is the raw upper critical threshold.
	UpperCritical uint8

	// UpperNonCritical is the raw upper non-critical threshold.
	UpperNonCritical uint8

	// LowerNonRecoverable is the raw lower non-recoverable threshold.
	LowerNonRecoverable uint8

	// LowerCritical is the raw lower critical threshold.
	LowerCritical uint8

	// LowerNonCritical is the raw lower non-critical threshold.
	LowerNonCritical uint8
}

// Record types. IPMI v2.0 rev 1.1 §43.
const (
	// TypeFullSensor is a Full Sensor Record. §43.1.
	TypeFullSensor RecordType = 0x01

	// TypeCompactSensor is a Compact Sensor Record. §43.2.
	TypeCompactSensor RecordType = 0x02
)

// Full Sensor Record layout as 0-based offsets into the whole record. IPMI
// v2.0 rev 1.1 Table 43-1 numbers the same bytes from 1.
const (
	// HeaderLength is the length of the record header.
	HeaderLength = 5

	// fullMinLength is a Full Sensor Record with an empty ID string.
	fullMinLength = 48

	// Version is the SDR version written by [FullSensor.Marshal].
	Version = 0x51

	offsetVersion          = 2
	offsetType             = 3
	offsetLength           = 4
	offsetOwnerID          = 5
	offsetOwnerLUN         = 6
	offsetNumber           = 7
	offsetEntity           = 8
	offsetInstance         = 9
	offsetSensorType       = 12
	offsetEventReadingType = 13
	offsetReadableMask     = 18
	offsetUnits1           = 20
	offsetBaseUnit         = 21
	offsetModifierUnit     = 22
	offsetLinearization    = 23
	offsetM                = 24
	offsetMTolerance       = 25
	offsetB                = 26
	offsetBAccuracy        = 27
	offsetExponents        = 29
	offsetThresholds       = 36
	offsetIDTypeLength     = 47
	offsetID               = 48
)

// Bit fields of the Full Sensor Record. IPMI v2.0 rev 1.1 Table 43-1.
const (
	formatShift       = 6
	percentageBit     = 0x01
	linearizationMask = 0x7F
	highBitsShift     = 6
	highBitsMask      = 0xC0
	tenBitShift       = 8
	tenBitSign        = 0x200
	tenBitRange       = 0x400
	exponentShift     = 4
	nibble            = 0x0F
	nibbleSign        = 0x08
	nibbleRange       = 0x10
	idTypeShift       = 6
	idTypeASCII8      = 3
	idLengthMask      = 0x1F
	thresholdCount    = 6
)

// ErrMalformedRecord reports SDR bytes that do not follow their layout.
var ErrMalformedRecord = errors.New("sdr: malformed record")

// ParseHeader parses the five-byte record header.
//
// Parameters:
//   - data: at least the header bytes.
//
// Returns:
//   - Header: the parsed header.
//   - error: [ErrMalformedRecord] for fewer than five bytes.
func ParseHeader(data []byte) (Header, error) {
	if len(data) < HeaderLength {
		return Header{}, fmt.Errorf("%w: %d-byte header", ErrMalformedRecord, len(data))
	}

	return Header{
		RecordID: binary.LittleEndian.Uint16(data),
		Version:  data[offsetVersion],
		Type:     RecordType(data[offsetType]),
		Length:   data[offsetLength],
	}, nil
}

// ParseFullSensor parses a whole Full Sensor Record including its header.
//
// Parameters:
//   - record: the record bytes.
//
// Returns:
//   - FullSensor: the parsed sensor.
//   - error: [ErrMalformedRecord] for another record type or a short record.
func ParseFullSensor(record []byte) (FullSensor, error) {
	header, err := ParseHeader(record)
	if err != nil {
		return FullSensor{}, err
	}

	if header.Type != TypeFullSensor || len(record) < fullMinLength {
		return FullSensor{}, fmt.Errorf("%w: record %d is type 0x%02X with %d bytes, not a full sensor record",
			ErrMalformedRecord, header.RecordID, uint8(header.Type), len(record))
	}

	return FullSensor{
		Name:             parseID(record[offsetIDTypeLength], record[offsetID:]),
		Thresholds:       parseThresholds(record),
		Factors:          parseFactors(record),
		RecordID:         header.RecordID,
		OwnerID:          record[offsetOwnerID],
		OwnerLUN:         record[offsetOwnerLUN],
		Number:           record[offsetNumber],
		Entity:           EntityID(record[offsetEntity]),
		EntityInstance:   record[offsetInstance],
		Type:             SensorType(record[offsetSensorType]),
		EventReadingType: record[offsetEventReadingType],
		Unit:             Unit(record[offsetBaseUnit]),
		ModifierUnit:     Unit(record[offsetModifierUnit]),
		Percentage:       record[offsetUnits1]&percentageBit != 0,
	}, nil
}

// Marshal returns the record bytes with the header included. The ID string is
// 8-bit ASCII. gpsu uses it to build the fake BMC's repository.
//
// Returns:
//   - []byte: the record.
func (s FullSensor) Marshal() []byte {
	name := s.Name[:min(len(s.Name), idLengthMask)]

	var record [fullMinLength]byte

	binary.LittleEndian.PutUint16(record[:], s.RecordID)

	record[offsetVersion] = Version
	record[offsetType] = byte(TypeFullSensor)
	record[offsetLength] = byte(fullMinLength - HeaderLength + len(name)) //nolint:gosec // name is at most 31 bytes.
	record[offsetOwnerID], record[offsetOwnerLUN], record[offsetNumber] = s.OwnerID, s.OwnerLUN, s.Number
	record[offsetEntity], record[offsetInstance] = byte(s.Entity), s.EntityInstance
	record[offsetSensorType], record[offsetEventReadingType] = byte(s.Type), s.EventReadingType
	record[offsetReadableMask] = s.Thresholds.Readable
	record[offsetUnits1] = byte(s.Factors.Format) << formatShift
	record[offsetBaseUnit], record[offsetModifierUnit] = byte(s.Unit), byte(s.ModifierUnit)
	record[offsetLinearization] = byte(s.Factors.Linearization)

	if s.Percentage {
		record[offsetUnits1] |= percentageBit
	}

	record[offsetM], record[offsetMTolerance] = splitTenBit(s.Factors.M)
	record[offsetB], record[offsetBAccuracy] = splitTenBit(s.Factors.B)
	record[offsetExponents] = nibbleBits(s.Factors.RExp)<<exponentShift | nibbleBits(s.Factors.BExp)

	copy(record[offsetThresholds:], []byte{
		s.Thresholds.UpperNonRecoverable, s.Thresholds.UpperCritical, s.Thresholds.UpperNonCritical,
		s.Thresholds.LowerNonRecoverable, s.Thresholds.LowerCritical, s.Thresholds.LowerNonCritical,
	})

	record[offsetIDTypeLength] = idTypeASCII8<<idTypeShift | byte(len(name)) //nolint:gosec // At most 31 bytes.

	return append(record[:], name...)
}

// parseFactors reads the conversion factors. IPMI v2.0 rev 1.1 Table 43-1,
// bytes 21 and 24 to 30.
//
// Parameters:
//   - record: a whole Full Sensor Record.
//
// Returns:
//   - Factors: the factors.
func parseFactors(record []byte) Factors {
	return Factors{
		M:             tenBit(record[offsetM], record[offsetMTolerance]),
		B:             tenBit(record[offsetB], record[offsetBAccuracy]),
		RExp:          signedNibble(record[offsetExponents] >> exponentShift),
		BExp:          signedNibble(record[offsetExponents] & nibble),
		Format:        AnalogFormat(record[offsetUnits1] >> formatShift),
		Linearization: Linearization(record[offsetLinearization] & linearizationMask),
	}
}

// parseThresholds reads the readable mask and the six raw thresholds. IPMI
// v2.0 rev 1.1 Table 43-1, bytes 20 and 37 to 42.
//
// Parameters:
//   - record: a whole Full Sensor Record.
//
// Returns:
//   - Thresholds: the thresholds.
func parseThresholds(record []byte) Thresholds {
	values := record[offsetThresholds : offsetThresholds+thresholdCount]

	return Thresholds{
		Readable:            record[offsetReadableMask],
		UpperNonRecoverable: values[0],
		UpperCritical:       values[1],
		UpperNonCritical:    values[2],
		LowerNonRecoverable: values[3],
		LowerCritical:       values[4],
		LowerNonCritical:    values[5],
	}
}

// parseID decodes the sensor ID string. IPMI v2.0 rev 1.1 §43.15: Dell and
// most BMCs use 8-bit ASCII. Other encodings are shown in hex.
//
// Parameters:
//   - typeLength: the ID String Type/Length Code.
//   - data: the bytes after it.
//
// Returns:
//   - string: the name.
func parseID(typeLength byte, data []byte) string {
	length := min(int(typeLength&idLengthMask), len(data))
	if typeLength>>idTypeShift == idTypeASCII8 {
		return strings.TrimRight(string(data[:length]), "\x00 ")
	}

	return fmt.Sprintf("%X", data[:length])
}

// tenBit assembles a signed 10-bit value from its low byte and the top two
// bits of the next byte. IPMI v2.0 rev 1.1 Table 43-1, bytes 24 to 27.
//
// Parameters:
//   - low: the least significant 8 bits.
//   - high: the byte whose bits [7:6] are the most significant bits.
//
// Returns:
//   - int16: the signed value.
func tenBit(low, high byte) int16 {
	value := int16(high&highBitsMask)<<(tenBitShift-highBitsShift) | int16(low)
	if value&tenBitSign != 0 {
		value -= tenBitRange
	}

	return value
}

// signedNibble sign-extends a 4-bit 2's complement value. IPMI v2.0 rev 1.1
// Table 43-1, byte 30.
//
// Parameters:
//   - value: the nibble in the low four bits.
//
// Returns:
//   - int8: the signed value.
func signedNibble(value byte) int8 {
	signed := int8(value & nibble)
	if signed&nibbleSign != 0 {
		signed -= nibbleRange
	}

	return signed
}

// splitTenBit splits a signed 10-bit value into its low byte and a byte whose
// bits [7:6] hold the top two bits. It reverses [tenBit].
//
// Parameters:
//   - value: the signed value, -512 to 511.
//
// Returns:
//   - low: the least significant 8 bits.
//   - high: the top two bits in bits [7:6].
func splitTenBit(value int16) (low, high byte) { //nolint:nonamedreturns // Same-type returns need names.
	bits := uint16(value) & (tenBitRange - 1) //nolint:gosec // Keeps the 10-bit 2's complement pattern.

	return byte(bits), byte(bits>>tenBitShift) << highBitsShift //nolint:gosec // Masked to 10 bits above.
}

// nibbleBits returns the 4-bit 2's complement pattern of a signed exponent.
// It reverses [signedNibble].
//
// Parameters:
//   - value: the signed value, -8 to 7.
//
// Returns:
//   - byte: the pattern in the low four bits.
func nibbleBits(value int8) byte {
	return byte(value) & nibble //nolint:gosec // Keeps the 4-bit 2's complement pattern.
}
