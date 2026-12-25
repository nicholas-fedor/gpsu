// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rmcpplus

import (
	"encoding/binary"
	"fmt"
	"slices"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// RAKP1 is RAKP Message 1. The remote console sends it.
//
// See IPMI v2.0 rev 1.1 §13.20, Table 13-11.
type RAKP1 struct {
	// Username is the user name. It holds up to 16 bytes and no NUL
	// characters.
	Username string

	// ConsoleRandom is the remote console random number (RM).
	ConsoleRandom [RandomLength]byte

	// BMCSessionID is the managed system session ID.
	BMCSessionID uint32

	// Tag matches RAKP Message 2 to this message.
	Tag uint8

	// Role is the requested maximum privilege level. A name-only lookup also
	// sets [RoleNameOnlyLookup].
	Role uint8
}

// RAKP2 is RAKP Message 2. The BMC sends it.
//
// See IPMI v2.0 rev 1.1 §13.21, Table 13-12. When Status is not [StatusOK]
// only Tag, Status, and ConsoleSessionID are present.
type RAKP2 struct {
	// AuthCode is the Key Exchange Authentication Code.
	AuthCode []byte

	// BMCRandom is the managed system random number (RC).
	BMCRandom [RandomLength]byte

	// BMCGUID is the managed system GUID.
	BMCGUID ipmi.GUID

	// ConsoleSessionID is the remote console session ID.
	ConsoleSessionID uint32

	// Tag is RAKP Message 1's tag.
	Tag uint8

	// Status is the RMCP+ status code.
	Status StatusCode
}

// RAKP3 is RAKP Message 3. The remote console sends it.
//
// See IPMI v2.0 rev 1.1 §13.22, Table 13-13.
type RAKP3 struct {
	// AuthCode is the Key Exchange Authentication Code. It is absent when
	// Status is an error.
	AuthCode []byte

	// BMCSessionID is the managed system session ID.
	BMCSessionID uint32

	// Tag matches RAKP Message 4 to this message.
	Tag uint8

	// Status reports whether the remote console accepted RAKP Message 2.
	Status StatusCode
}

// RAKP4 is RAKP Message 4. The BMC sends it.
//
// See IPMI v2.0 rev 1.1 §13.23, Table 13-14.
type RAKP4 struct {
	// ICV is the Integrity Check Value. It is absent when Status is an error.
	ICV []byte

	// ConsoleSessionID is the remote console session ID.
	ConsoleSessionID uint32

	// Tag is RAKP Message 3's tag.
	Tag uint8

	// Status is the RMCP+ status code.
	Status StatusCode
}

// RoleNameOnlyLookup is the Requested Maximum Privilege Level bit that looks
// the user up by name alone. IPMI v2.0 rev 1.1 §13.20, Table 13-11, bit 4.
const RoleNameOnlyLookup uint8 = 0x10

// RAKP message layout. IPMI v2.0 rev 1.1 Tables 13-11 to 13-14.
const (
	// rakpHeaderLength is the length of the header every RAKP message shares.
	// It holds the tag, the status or reserved byte, two reserved bytes, and a
	// session ID.
	rakpHeaderLength = 8

	// rakp1RandomOffset is RM in RAKP Message 1.
	rakp1RandomOffset = 8

	// rakp1RoleOffset is the requested role in RAKP Message 1.
	rakp1RoleOffset = 24

	// rakp1NameLengthOffset is the user name length in RAKP Message 1.
	rakp1NameLengthOffset = 27

	// rakp1NameOffset is the user name in RAKP Message 1.
	rakp1NameOffset = 28

	// rakp2RandomOffset is RC in RAKP Message 2.
	rakp2RandomOffset = 8

	// rakp2GUIDOffset is GUIDC in RAKP Message 2.
	rakp2GUIDOffset = 24

	// rakp2AuthCodeOffset is the authentication code in RAKP Message 2.
	rakp2AuthCodeOffset = 40
)

// Marshal returns the payload bytes.
//
// Returns:
//   - []byte: RAKP Message 1.
//   - error: [ErrMalformedPacket] for a user name longer than 16 bytes.
func (m RAKP1) Marshal() ([]byte, error) {
	if len(m.Username) > MaxUsernameLength {
		return nil, fmt.Errorf("%w: %d-byte user name", ErrMalformedPacket, len(m.Username))
	}

	var out [rakp1NameOffset]byte

	out[0] = m.Tag
	binary.LittleEndian.PutUint32(out[sessionIDOffset:], m.BMCSessionID)
	copy(out[rakp1RandomOffset:], m.ConsoleRandom[:])

	out[rakp1RoleOffset] = m.Role
	out[rakp1NameLengthOffset] = byte(len(m.Username)) //nolint:gosec // Checked against MaxUsernameLength above.

	return append(out[:], m.Username...), nil
}

// UnmarshalRAKP1 parses RAKP Message 1.
//
// Parameters:
//   - payload: the payload bytes.
//
// Returns:
//   - RAKP1: the parsed message.
//   - error: [ErrMalformedPacket] for a wrong length.
func UnmarshalRAKP1(payload []byte) (RAKP1, error) {
	if len(payload) < rakp1NameOffset {
		return RAKP1{}, fmt.Errorf("%w: %d-byte RAKP Message 1", ErrMalformedPacket, len(payload))
	}

	nameLength := int(payload[rakp1NameLengthOffset])
	if nameLength > MaxUsernameLength || len(payload) != rakp1NameOffset+nameLength {
		return RAKP1{}, fmt.Errorf("%w: RAKP Message 1 user name length %d", ErrMalformedPacket, nameLength)
	}

	msg := RAKP1{
		Username:      string(payload[rakp1NameOffset:]),
		ConsoleRandom: [RandomLength]byte{},
		BMCSessionID:  binary.LittleEndian.Uint32(payload[sessionIDOffset:]),
		Tag:           payload[0],
		Role:          payload[rakp1RoleOffset],
	}

	copy(msg.ConsoleRandom[:], payload[rakp1RandomOffset:rakp1RoleOffset])

	return msg, nil
}

// Marshal returns the payload bytes.
//
// Returns:
//   - []byte: RAKP Message 2, or its first 8 bytes when Status is an error.
func (m RAKP2) Marshal() []byte {
	out := rakpHeader(m.Tag, m.Status, m.ConsoleSessionID)
	if m.Status != StatusOK {
		return out
	}

	out = append(out, m.BMCRandom[:]...)
	out = append(out, m.BMCGUID[:]...)

	return append(out, m.AuthCode...)
}

// UnmarshalRAKP2 parses RAKP Message 2.
//
// Parameters:
//   - payload: the payload bytes.
//
// Returns:
//   - RAKP2: the parsed message. Its Status may be an error.
//   - error: [ErrMalformedPacket] for a wrong length.
func UnmarshalRAKP2(payload []byte) (RAKP2, error) {
	if len(payload) < rakpHeaderLength {
		return RAKP2{}, fmt.Errorf("%w: %d-byte RAKP Message 2", ErrMalformedPacket, len(payload))
	}

	msg := RAKP2{
		AuthCode:         nil,
		BMCRandom:        [RandomLength]byte{},
		BMCGUID:          ipmi.GUID{},
		ConsoleSessionID: binary.LittleEndian.Uint32(payload[sessionIDOffset:]),
		Tag:              payload[0],
		Status:           StatusCode(payload[1]),
	}

	if msg.Status != StatusOK {
		return msg, nil
	}

	if len(payload) < rakp2AuthCodeOffset {
		return RAKP2{}, fmt.Errorf("%w: %d-byte RAKP Message 2", ErrMalformedPacket, len(payload))
	}

	copy(msg.BMCRandom[:], payload[rakp2RandomOffset:rakp2GUIDOffset])
	copy(msg.BMCGUID[:], payload[rakp2GUIDOffset:rakp2AuthCodeOffset])

	msg.AuthCode = slices.Clone(payload[rakp2AuthCodeOffset:])

	return msg, nil
}

// Marshal returns the payload bytes.
//
// Returns:
//   - []byte: RAKP Message 3.
func (m RAKP3) Marshal() []byte {
	return append(rakpHeader(m.Tag, m.Status, m.BMCSessionID), m.AuthCode...)
}

// UnmarshalRAKP3 parses RAKP Message 3.
//
// Parameters:
//   - payload: the payload bytes.
//
// Returns:
//   - RAKP3: the parsed message.
//   - error: [ErrMalformedPacket] for a short message.
func UnmarshalRAKP3(payload []byte) (RAKP3, error) {
	if len(payload) < rakpHeaderLength {
		return RAKP3{}, fmt.Errorf("%w: %d-byte RAKP Message 3", ErrMalformedPacket, len(payload))
	}

	return RAKP3{
		AuthCode:     slices.Clone(payload[rakpHeaderLength:]),
		BMCSessionID: binary.LittleEndian.Uint32(payload[sessionIDOffset:]),
		Tag:          payload[0],
		Status:       StatusCode(payload[1]),
	}, nil
}

// Marshal returns the payload bytes.
//
// Returns:
//   - []byte: RAKP Message 4.
func (m RAKP4) Marshal() []byte {
	return append(rakpHeader(m.Tag, m.Status, m.ConsoleSessionID), m.ICV...)
}

// UnmarshalRAKP4 parses RAKP Message 4.
//
// Parameters:
//   - payload: the payload bytes.
//
// Returns:
//   - RAKP4: the parsed message. Its Status may be an error.
//   - error: [ErrMalformedPacket] for a short message.
func UnmarshalRAKP4(payload []byte) (RAKP4, error) {
	if len(payload) < rakpHeaderLength {
		return RAKP4{}, fmt.Errorf("%w: %d-byte RAKP Message 4", ErrMalformedPacket, len(payload))
	}

	return RAKP4{
		ICV:              slices.Clone(payload[rakpHeaderLength:]),
		ConsoleSessionID: binary.LittleEndian.Uint32(payload[sessionIDOffset:]),
		Tag:              payload[0],
		Status:           StatusCode(payload[1]),
	}, nil
}

// rakpHeader returns the first eight bytes shared by RAKP Messages 2 to 4.
//
// Parameters:
//   - tag: the message tag.
//   - status: the status code.
//   - sessionID: the session ID the message carries.
//
// Returns:
//   - []byte: the eight header bytes.
func rakpHeader(tag uint8, status StatusCode, sessionID uint32) []byte {
	var out [rakpHeaderLength]byte

	out[0], out[1] = tag, byte(status)
	binary.LittleEndian.PutUint32(out[sessionIDOffset:], sessionID)

	return out[:]
}
