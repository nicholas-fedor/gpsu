// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rmcpplus

import (
	"crypto/hmac"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
)

// PayloadType identifies what an RMCP+ packet carries.
//
// See IPMI v2.0 rev 1.1 §13.27.3, Table 13-16.
type PayloadType uint8

// Format is the session header format of an IPMI packet.
type Format uint8

// Packet is an IPMI v2.0 RMCP+ session packet. Its payload is in plain text.
//
// See IPMI v2.0 rev 1.1 §13.6, Table 13-8, the "IPMI 2.0 RMCP+" column.
type Packet struct {
	// Payload is the payload data. It is decrypted when the packet was
	// encrypted.
	Payload []byte

	// SessionID is the receiver's session ID, or zero outside a session.
	SessionID uint32

	// Sequence is the session sequence number, or zero outside a session.
	Sequence uint32

	// PayloadType is the type of the payload.
	PayloadType PayloadType

	// Encrypted reports a payload encrypted with the confidentiality
	// algorithm.
	Encrypted bool

	// Authenticated reports a packet signed with the integrity algorithm.
	Authenticated bool
}

// Payload types gpsu sends and receives. IPMI v2.0 rev 1.1 Table 13-16.
const (
	// PayloadIPMI is an IPMI message.
	PayloadIPMI PayloadType = 0x00

	// PayloadOpenSessionRequest is an RMCP+ Open Session Request.
	PayloadOpenSessionRequest PayloadType = 0x10

	// PayloadOpenSessionResponse is an RMCP+ Open Session Response.
	PayloadOpenSessionResponse PayloadType = 0x11

	// PayloadRAKP1 is RAKP Message 1.
	PayloadRAKP1 PayloadType = 0x12

	// PayloadRAKP2 is RAKP Message 2.
	PayloadRAKP2 PayloadType = 0x13

	// PayloadRAKP3 is RAKP Message 3.
	PayloadRAKP3 PayloadType = 0x14

	// PayloadRAKP4 is RAKP Message 4.
	PayloadRAKP4 PayloadType = 0x15
)

// Session header formats of the Auth Type / Format field. IPMI v2.0 rev 1.1
// Table 13-8.
const (
	// FormatV15 is an IPMI v1.5 session header with authentication type
	// none. gpsu only uses it outside a session. It carries Get Channel
	// Authentication Capabilities.
	FormatV15 Format = 0x00

	// FormatRMCPPlus is an IPMI v2.0 RMCP+ session header.
	FormatRMCPPlus Format = 0x06
)

// RMCP header values. IPMI v2.0 rev 1.1 §13.1.3, Table 13-2, and the RMCP
// rows of Table 13-8.
const (
	// rmcpHeaderLength is the length of the RMCP header.
	rmcpHeaderLength = 4

	// rmcpVersion is RMCP Version 1.0 as ASF 2.0 defines it.
	rmcpVersion = 0x06

	// rmcpSequenceNoAck is the RMCP sequence number IPMI uses. It asks for no
	// RMCP ACK.
	rmcpSequenceNoAck = 0xFF

	// rmcpClassIPMI is the normal (not ACK) IPMI class of message.
	rmcpClassIPMI = 0x07
)

// IPMI v1.5 session header layout for authentication type none. IPMI v2.0 rev
// 1.1 Table 13-8, the "IPMI 1.5" column.
const (
	// v15HeaderLength is the Auth Type, sequence number, session ID, and
	// message length fields.
	v15HeaderLength = 10

	// v15LengthOffset is where the one-byte message length sits. It counts
	// from the end of the RMCP header.
	v15LengthOffset = 9

	// maxV15Message is the longest message a one-byte length can carry.
	maxV15Message = 0xFF
)

// IPMI v2.0 RMCP+ session header and trailer layout. IPMI v2.0 rev 1.1
// Table 13-8, the "IPMI 2.0 RMCP+" column.
const (
	// v2HeaderLength is the Auth Type / Format, payload type, session ID,
	// sequence number, and payload length fields.
	v2HeaderLength = 12

	// v2PayloadTypeOffset is the payload type. It counts from the end of the
	// RMCP header.
	v2PayloadTypeOffset = 1

	// v2SessionIDOffset is the session ID.
	v2SessionIDOffset = 2

	// v2SequenceOffset is the session sequence number.
	v2SequenceOffset = 6

	// v2LengthOffset is the payload length.
	v2LengthOffset = 10

	// encryptedBit marks an encrypted payload.
	encryptedBit = 0x80

	// authenticatedBit marks an authenticated packet.
	authenticatedBit = 0x40

	// payloadTypeMask keeps the 6-bit payload type.
	payloadTypeMask = 0x3F

	// trailerFixedLength is the Pad Length and Next Header fields.
	trailerFixedLength = 2

	// integrityPadByte fills the integrity pad.
	integrityPadByte = 0xFF

	// nextHeader is the Next Header value of RMCP+ packets.
	nextHeader = 0x07

	// integrityAlignment is the multiple the AuthCode's input length is padded
	// to.
	integrityAlignment = 4

	// maxPayload is the longest payload the 2-byte length field can carry.
	maxPayload = 0xFFFF
)

// Packet errors.
var (
	// ErrMalformedPacket reports bytes that are not a valid IPMI packet.
	ErrMalformedPacket = errors.New("rmcpplus: malformed packet")

	// ErrIntegrity reports a packet whose AuthCode does not match its
	// contents. It also reports a payload that does not decrypt.
	ErrIntegrity = errors.New("rmcpplus: integrity check failed")

	// ErrNoSessionKeys reports an authenticated or encrypted packet handled
	// without session keys.
	ErrNoSessionKeys = errors.New("rmcpplus: no session keys")
)

// PeekFormat returns the session header format of a received packet.
//
// Parameters:
//   - packet: the received bytes. They start with the RMCP header.
//
// Returns:
//   - Format: [FormatV15] or [FormatRMCPPlus].
//   - error: [ErrMalformedPacket] for a bad RMCP header or another format.
func PeekFormat(packet []byte) (Format, error) {
	if len(packet) <= rmcpHeaderLength {
		return 0, fmt.Errorf("%w: %d bytes", ErrMalformedPacket, len(packet))
	}

	if packet[0] != rmcpVersion || packet[3] != rmcpClassIPMI {
		return 0, fmt.Errorf("%w: RMCP header % X is not IPMI", ErrMalformedPacket, packet[:rmcpHeaderLength])
	}

	switch format := Format(packet[rmcpHeaderLength]); format {
	case FormatV15, FormatRMCPPlus:
		return format, nil
	default:
		return 0, fmt.Errorf("%w: authentication type 0x%02X", ErrMalformedPacket, uint8(format))
	}
}

// PeekSessionID returns the session ID of a received RMCP+ packet without
// checking its integrity. A BMC uses it to find the session whose keys verify
// the packet.
//
// Parameters:
//   - packet: the received bytes. They start with the RMCP header.
//
// Returns:
//   - uint32: the session ID field.
//   - error: [ErrMalformedPacket] for a packet that is not RMCP+.
func PeekSessionID(packet []byte) (uint32, error) {
	header, _, err := decodeHeader(packet)
	if err != nil {
		return 0, err
	}

	return header.SessionID, nil
}

// EncodeV15 wraps an IPMI message in an RMCP header and an IPMI v1.5 session
// header. A message sent outside a session takes this form. The session header
// has authentication type none, session ID zero, and sequence number zero.
//
// IPMI v2.0 rev 1.1 §22.13, Table 22-15: Get Channel Authentication
// Capabilities is sent this way before a session exists.
//
// Parameters:
//   - message: the IPMI LAN message.
//
// Returns:
//   - []byte: the packet.
//   - error: [ErrMalformedPacket] when message is longer than 255 bytes.
func EncodeV15(message []byte) ([]byte, error) {
	if len(message) > maxV15Message {
		return nil, fmt.Errorf("%w: %d-byte message", ErrMalformedPacket, len(message))
	}

	var header [rmcpHeaderLength + v15HeaderLength]byte

	writeRMCPHeader(header[:])

	header[rmcpHeaderLength+v15LengthOffset] = byte(len(message)) //nolint:gosec // Checked against maxV15Message above.

	return append(header[:], message...), nil
}

// DecodeV15 returns the IPMI message of an IPMI v1.5 packet with
// authentication type none.
//
// Parameters:
//   - packet: the received bytes. They start with the RMCP header.
//
// Returns:
//   - []byte: the IPMI LAN message.
//   - error: [ErrMalformedPacket] for another format or a wrong length.
func DecodeV15(packet []byte) ([]byte, error) {
	format, err := PeekFormat(packet)
	if err != nil {
		return nil, err
	}

	if format != FormatV15 || len(packet) < rmcpHeaderLength+v15HeaderLength {
		return nil, fmt.Errorf("%w: not an IPMI v1.5 packet without authentication", ErrMalformedPacket)
	}

	length := int(packet[rmcpHeaderLength+v15LengthOffset])
	message := packet[rmcpHeaderLength+v15HeaderLength:]

	if len(message) != length {
		return nil, fmt.Errorf("%w: message length %d, header says %d", ErrMalformedPacket, len(message), length)
	}

	return slices.Clone(message), nil
}

// Encode returns the bytes of an RMCP+ packet.
//
// An encrypted payload gets a fresh random IV from random. An authenticated
// packet gets the integrity pad, Pad Length, and Next Header. It also gets an
// AuthCode over everything from the Auth Type / Format field through Next
// Header. IPMI v2.0 rev 1.1 §13.28.4 and Table 13-8.
//
// Parameters:
//   - packet: the packet to encode. Its payload is plain text.
//   - keys: the session keys, or nil for an unauthenticated, unencrypted
//     packet.
//   - random: the source of encryption IVs.
//
// Returns:
//   - []byte: the packet bytes.
//   - error: [ErrNoSessionKeys] when the packet needs keys that are missing,
//     [ErrMalformedPacket] for an oversized payload, or a random source error.
func Encode(packet Packet, keys *SessionKeys, random io.Reader) ([]byte, error) {
	if (packet.Encrypted || packet.Authenticated) && keys == nil {
		return nil, ErrNoSessionKeys
	}

	payload := packet.Payload
	if packet.Encrypted {
		sealed, err := keys.encrypt(payload, random)
		if err != nil {
			return nil, err
		}

		payload = sealed
	}

	if len(payload) > maxPayload {
		return nil, fmt.Errorf("%w: %d-byte payload", ErrMalformedPacket, len(payload))
	}

	var header [rmcpHeaderLength + v2HeaderLength]byte

	writeRMCPHeader(header[:])

	session := header[rmcpHeaderLength:]

	session[0] = byte(FormatRMCPPlus)
	session[v2PayloadTypeOffset] = packet.flags()
	binary.LittleEndian.PutUint32(session[v2SessionIDOffset:], packet.SessionID)
	binary.LittleEndian.PutUint32(session[v2SequenceOffset:], packet.Sequence)
	//nolint:gosec // Checked against maxPayload above.
	binary.LittleEndian.PutUint16(session[v2LengthOffset:], uint16(len(payload)))

	out := append(header[:], payload...)
	if !packet.Authenticated {
		return out, nil
	}

	pad := (integrityAlignment - (len(out)-rmcpHeaderLength+trailerFixedLength)%integrityAlignment) % integrityAlignment
	for range pad {
		out = append(out, integrityPadByte)
	}

	out = append(out, byte(pad), nextHeader)

	return append(out, keys.authCode(out[rmcpHeaderLength:])...), nil
}

// Decode parses an RMCP+ packet. It checks the AuthCode and decrypts the
// payload.
//
// Parameters:
//   - packet: the received bytes. They start with the RMCP header.
//   - keys: the session keys, or nil before a session is active.
//
// Returns:
//   - Packet: the packet with a plain text payload.
//   - error: [ErrMalformedPacket] for a bad layout, [ErrIntegrity] for a bad
//     AuthCode or payload padding, or [ErrNoSessionKeys] for a protected
//     packet without keys.
func Decode(packet []byte, keys *SessionKeys) (Packet, error) {
	decoded, session, err := decodeHeader(packet)
	if err != nil {
		return Packet{}, err
	}

	if (decoded.Encrypted || decoded.Authenticated) && keys == nil {
		return Packet{}, ErrNoSessionKeys
	}

	var payload []byte

	if decoded.Authenticated {
		payload, err = signedPayload(session, keys)
	} else {
		payload, err = plainPayload(session)
	}

	if err != nil {
		return Packet{}, err
	}

	if decoded.Encrypted {
		payload, err = keys.decrypt(payload)
		if err != nil {
			return Packet{}, err
		}
	}

	if len(payload) > 0 {
		decoded.Payload = payload
	}

	return decoded, nil
}

// flags returns the payload type byte with its encryption and authentication
// bits.
//
// Returns:
//   - byte: the Payload Type field.
func (p Packet) flags() byte {
	flags := byte(p.PayloadType) & payloadTypeMask
	if p.Encrypted {
		flags |= encryptedBit
	}

	if p.Authenticated {
		flags |= authenticatedBit
	}

	return flags
}

// decodeHeader validates the RMCP and RMCP+ session headers.
//
// Parameters:
//   - packet: the received bytes. They start with the RMCP header.
//
// Returns:
//   - Packet: the header fields. It has no payload yet.
//   - []byte: the packet from the Auth Type / Format field onward.
//   - error: [ErrMalformedPacket] for a bad header or another format.
func decodeHeader(packet []byte) (Packet, []byte, error) {
	format, err := PeekFormat(packet)
	if err != nil {
		return Packet{}, nil, err
	}

	if format != FormatRMCPPlus || len(packet) < rmcpHeaderLength+v2HeaderLength {
		return Packet{}, nil, fmt.Errorf("%w: not an RMCP+ packet", ErrMalformedPacket)
	}

	session := packet[rmcpHeaderLength:]
	flags := session[v2PayloadTypeOffset]

	return Packet{
		Payload:       nil,
		SessionID:     binary.LittleEndian.Uint32(session[v2SessionIDOffset:]),
		Sequence:      binary.LittleEndian.Uint32(session[v2SequenceOffset:]),
		PayloadType:   PayloadType(flags & payloadTypeMask),
		Encrypted:     flags&encryptedBit != 0,
		Authenticated: flags&authenticatedBit != 0,
	}, session, nil
}

// payloadEnd returns where the payload of a session ends.
//
// Parameters:
//   - session: the packet from the Auth Type / Format field onward.
//
// Returns:
//   - int: the offset just past the payload.
//   - error: [ErrMalformedPacket] when the payload length exceeds the packet.
func payloadEnd(session []byte) (int, error) {
	end := v2HeaderLength + int(binary.LittleEndian.Uint16(session[v2LengthOffset:]))
	if end > len(session) {
		return 0, fmt.Errorf("%w: payload length %d exceeds the packet", ErrMalformedPacket, end-v2HeaderLength)
	}

	return end, nil
}

// plainPayload returns the payload of an unauthenticated packet. Such a packet
// has no session trailer.
//
// Parameters:
//   - session: the packet from the Auth Type / Format field onward.
//
// Returns:
//   - []byte: a copy of the payload.
//   - error: [ErrMalformedPacket] for a wrong length.
func plainPayload(session []byte) ([]byte, error) {
	end, err := payloadEnd(session)
	if err != nil {
		return nil, err
	}

	if end != len(session) {
		return nil, fmt.Errorf("%w: %d bytes after an unauthenticated payload", ErrMalformedPacket, len(session)-end)
	}

	return slices.Clone(session[v2HeaderLength:end]), nil
}

// signedPayload checks the session trailer and AuthCode of an authenticated
// packet and returns its payload. IPMI v2.0 rev 1.1 §13.28.4 and Table 13-8.
//
// Parameters:
//   - session: the packet from the Auth Type / Format field onward.
//   - keys: the session keys.
//
// Returns:
//   - []byte: a copy of the payload. It is still encrypted if it was.
//   - error: [ErrMalformedPacket] for a bad length or trailer, or
//     [ErrIntegrity] for an AuthCode that does not match.
func signedPayload(session []byte, keys *SessionKeys) ([]byte, error) {
	end, err := payloadEnd(session)
	if err != nil {
		return nil, err
	}

	signed := len(session) - keys.suite.authCodeLength()
	if signed < end+trailerFixedLength {
		return nil, fmt.Errorf("%w: no room for the session trailer", ErrMalformedPacket)
	}

	pad := int(session[signed-trailerFixedLength])
	if session[signed-1] != nextHeader || end+pad+trailerFixedLength != signed {
		return nil, fmt.Errorf("%w: bad session trailer", ErrMalformedPacket)
	}

	for _, b := range session[end : end+pad] {
		if b != integrityPadByte {
			return nil, fmt.Errorf("%w: integrity pad byte 0x%02X", ErrMalformedPacket, b)
		}
	}

	if !hmac.Equal(session[signed:], keys.authCode(session[:signed])) {
		return nil, ErrIntegrity
	}

	return slices.Clone(session[v2HeaderLength:end]), nil
}

// writeRMCPHeader fills the first four bytes with the RMCP header of an IPMI
// message. IPMI v2.0 rev 1.1 §13.1.3, Table 13-2.
//
// Parameters:
//   - packet: a buffer of at least four bytes.
func writeRMCPHeader(packet []byte) {
	packet[0] = rmcpVersion
	packet[1] = 0
	packet[2] = rmcpSequenceNoAck
	packet[3] = rmcpClassIPMI
}
