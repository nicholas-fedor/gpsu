// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rmcpplus

import (
	"bytes"
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// TestEncodeV15Golden covers the pre-session Get Channel Authentication
// Capabilities packet byte for byte. The RMCP header comes first. A v1.5
// session header follows. It has authentication type none, sequence zero,
// session ID zero, and the message length. The IPMI message comes last. IPMI
// v2.0 rev 1.1 Table 13-8 and Table 22-15.
func TestEncodeV15Golden(t *testing.T) {
	t.Parallel()

	message := ipmi.EncodeRequest(ipmi.GetChannelAuthCapabilitiesRequest(ipmi.PrivilegeAdministrator), 0)

	packet, err := EncodeV15(message)
	require.NoError(t, err)

	assert.Equal(t, []byte{
		0x06, 0x00, 0xFF, 0x07,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x09,
		0x20, 0x18, 0xC8, 0x81, 0x00, 0x38, 0x8E, 0x04, 0xB5,
	}, packet)

	decoded, err := DecodeV15(packet)
	require.NoError(t, err)
	assert.Equal(t, message, decoded)

	_, err = EncodeV15(make([]byte, maxV15Message+1))
	require.ErrorIs(t, err, ErrMalformedPacket)
}

// TestPacketRoundTrip covers every combination of authentication and
// encryption for both suites. What one end encodes, the other decodes.
func TestPacketRoundTrip(t *testing.T) {
	t.Parallel()

	for _, suite := range []CipherSuite{Suite3, Suite17} {
		keys := NewSessionKeys(suite, []byte("session integrity key"))

		for _, flags := range []struct{ encrypted, authenticated bool }{
			{encrypted: false, authenticated: false},
			{encrypted: false, authenticated: true},
			{encrypted: true, authenticated: true},
		} {
			for length := range 9 {
				packet := Packet{
					Payload:       payloadOf(length),
					SessionID:     0xA1B2C3D4,
					Sequence:      uint32(length + 1),
					PayloadType:   PayloadIPMI,
					Encrypted:     flags.encrypted,
					Authenticated: flags.authenticated,
				}

				wire, err := Encode(packet, keys, rand.Reader)
				require.NoError(t, err)

				if packet.Authenticated {
					signed := len(wire) - rmcpHeaderLength - suite.authCodeLength()
					assert.Zero(t, signed%integrityAlignment, "AuthCode input must be DWORD aligned")
				}

				decoded, err := Decode(wire, keys)
				require.NoError(t, err)
				assert.Equal(t, packet, decoded, "%s %+v length %d", suite, flags, length)
			}
		}
	}
}

// TestDecodeRejectsTampering covers a flipped bit anywhere in an
// authenticated packet. It also covers a packet signed with other keys.
func TestDecodeRejectsTampering(t *testing.T) {
	t.Parallel()

	keys := NewSessionKeys(Suite17, []byte("session integrity key"))
	packet := Packet{
		Payload:       []byte{0x01, 0x02, 0x03},
		SessionID:     7,
		Sequence:      1,
		PayloadType:   PayloadIPMI,
		Encrypted:     true,
		Authenticated: true,
	}

	wire, err := Encode(packet, keys, rand.Reader)
	require.NoError(t, err)

	for i := rmcpHeaderLength; i < len(wire); i++ {
		tampered := append([]byte(nil), wire...)
		tampered[i] ^= 0x01

		_, decodeErr := Decode(tampered, keys)
		require.Error(t, decodeErr, "flipped byte %d", i)
	}

	_, err = Decode(wire, NewSessionKeys(Suite17, []byte("another key")))
	require.ErrorIs(t, err, ErrIntegrity)
}

// TestPacketKeyRequirements covers protected packets handled without keys.
func TestPacketKeyRequirements(t *testing.T) {
	t.Parallel()

	packet := Packet{Payload: nil, SessionID: 1, Sequence: 1, PayloadType: PayloadIPMI, Encrypted: false, Authenticated: true}

	_, err := Encode(packet, nil, rand.Reader)
	require.ErrorIs(t, err, ErrNoSessionKeys)

	wire, err := Encode(packet, NewSessionKeys(Suite3, []byte("sik")), rand.Reader)
	require.NoError(t, err)

	_, err = Decode(wire, nil)
	require.ErrorIs(t, err, ErrNoSessionKeys)
}

// TestDecodeRejectsMalformed covers headers and lengths that do not describe
// an RMCP+ packet.
func TestDecodeRejectsMalformed(t *testing.T) {
	t.Parallel()

	plain, err := Encode(Packet{
		Payload: []byte{1, 2, 3}, SessionID: 0, Sequence: 0, PayloadType: PayloadOpenSessionRequest,
		Encrypted: false, Authenticated: false,
	}, nil, rand.Reader)
	require.NoError(t, err)

	v15, err := EncodeV15([]byte{1})
	require.NoError(t, err)

	tests := map[string][]byte{
		"empty":             nil,
		"not RMCP":          append([]byte{0x05}, plain[1:]...),
		"ASF class":         append([]byte{0x06, 0x00, 0xFF, 0x06}, plain[4:]...),
		"other auth type":   append(append([]byte(nil), plain[:4]...), append([]byte{0x02}, plain[5:]...)...),
		"v1.5 as RMCP+":     v15,
		"truncated payload": plain[:len(plain)-1],
		"trailing bytes":    append(append([]byte(nil), plain...), 0x00),
		"short header":      plain[:10],
	}

	for name, wire := range tests {
		_, decodeErr := Decode(wire, nil)
		require.ErrorIs(t, decodeErr, ErrMalformedPacket, name)
	}

	_, err = DecodeV15(plain)
	require.ErrorIs(t, err, ErrMalformedPacket)

	_, err = DecodeV15(append(append([]byte(nil), v15...), 0x00))
	require.ErrorIs(t, err, ErrMalformedPacket)
}

// TestPeekFormat covers both formats a fake BMC dispatches on.
func TestPeekFormat(t *testing.T) {
	t.Parallel()

	v15, err := EncodeV15([]byte{1})
	require.NoError(t, err)

	format, err := PeekFormat(v15)
	require.NoError(t, err)
	assert.Equal(t, FormatV15, format)

	v2, err := Encode(Packet{
		Payload: nil, SessionID: 0, Sequence: 0, PayloadType: PayloadIPMI, Encrypted: false, Authenticated: false,
	}, nil, rand.Reader)
	require.NoError(t, err)

	format, err = PeekFormat(v2)
	require.NoError(t, err)
	assert.Equal(t, FormatRMCPPlus, format)
}

// payloadOf returns length bytes of 5Ah. It returns nil for zero. That is how
// [Decode] reports an empty payload.
//
// Parameters:
//   - length: the payload length.
//
// Returns:
//   - []byte: the payload.
func payloadOf(length int) []byte {
	if length == 0 {
		return nil
	}

	return bytes.Repeat([]byte{0x5A}, length)
}
