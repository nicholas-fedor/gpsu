// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rmcpplus

import (
	"bytes"
	"crypto/hmac"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
)

// Handshake holds the values both ends of a RAKP exchange know once RAKP
// Message 2 has arrived. Every authentication code and the session integrity
// key are computed from them.
//
// See IPMI v2.0 rev 1.1 §13.31, "RMCP+ Authenticated Key-Exchange Protocol".
type Handshake struct {
	// Username is the user name sent in RAKP Message 1 (UNameM).
	Username string

	// Suite is the negotiated cipher suite.
	Suite CipherSuite

	// ConsoleRandom is the remote console random number (RM).
	ConsoleRandom [RandomLength]byte

	// BMCRandom is the managed system random number (RC).
	BMCRandom [RandomLength]byte

	// BMCGUID is the managed system GUID (GUIDC).
	BMCGUID [GUIDLength]byte

	// ConsoleSessionID is the remote console session ID (SIDM).
	ConsoleSessionID uint32

	// BMCSessionID is the managed system session ID (SIDC).
	BMCSessionID uint32

	// Role is the whole requested role byte of RAKP Message 1 (RoleM). It
	// includes the name-only lookup bit.
	Role uint8
}

// Lengths of the RAKP values. IPMI v2.0 rev 1.1 §13.20, §13.21, and §13.33.
const (
	// RandomLength is the length of RM and RC.
	RandomLength = 16

	// GUIDLength is the length of GUIDC.
	GUIDLength = 16

	// KeyLength is the length of a user key (K[UID]) and of the BMC key (KG).
	// A password shorter than this is padded with zeros. IPMI v2.0 rev 1.1
	// §13.33.
	KeyLength = 20

	// MaxUsernameLength is the longest user name RAKP Message 1 carries.
	MaxUsernameLength = 16

	// sessionIDLength is the length of a session ID in an HMAC input.
	sessionIDLength = 4

	// additionalKeyLength is the length of the constant that generates K1 and
	// K2. IPMI v2.0 rev 1.1 §13.32 lists each constant as 20 octets. Its text
	// says "up to the HMAC block size". BMCs use the listed 20 octets for
	// SHA-256 suites too.
	additionalKeyLength = 20

	// constantK1 and constantK2 are the octets repeated to generate K1 and
	// K2. IPMI v2.0 rev 1.1 §13.32.
	constantK1, constantK2 = 0x01, 0x02
)

// ErrKeyTooLong reports a password or BMC key longer than [KeyLength].
var ErrKeyTooLong = errors.New("rmcpplus: key longer than 20 bytes")

// UserKey returns a password or BMC key padded with zeros to [KeyLength].
//
// IPMI v2.0 rev 1.1 §13.33 makes user passwords and KG 20-byte keys. A
// shorter value is padded with 00h bytes.
//
// Parameters:
//   - key: the password or BMC key.
//
// Returns:
//   - []byte: the 20-byte key.
//   - error: [ErrKeyTooLong] when key is longer than 20 bytes.
func UserKey(key string) ([]byte, error) {
	if len(key) > KeyLength {
		return nil, fmt.Errorf("%w: %d bytes", ErrKeyTooLong, len(key))
	}

	var padded [KeyLength]byte

	copy(padded[:], key)

	return padded[:], nil
}

// RAKP2AuthCode returns the Key Exchange Authentication Code of RAKP Message
// 2. It is an HMAC keyed with the user key over SIDM, SIDC, RM, RC, GUIDC,
// RoleM, ULengthM, and UNameM. IPMI v2.0 rev 1.1 §13.31 and Table 13-12.
//
// Parameters:
//   - userKey: the 20-byte user key (K[UID]).
//
// Returns:
//   - []byte: the full-length HMAC.
func (h Handshake) RAKP2AuthCode(userKey []byte) []byte {
	mac := hmac.New(h.Suite.authHash(), userKey)
	writeSessionID(mac, h.ConsoleSessionID)
	writeSessionID(mac, h.BMCSessionID)
	write(mac, h.ConsoleRandom[:])
	write(mac, h.BMCRandom[:])
	write(mac, h.BMCGUID[:])
	h.writeUser(mac)

	return mac.Sum(nil)
}

// RAKP3AuthCode returns the Key Exchange Authentication Code of RAKP Message
// 3. It is an HMAC keyed with the user key over RC, SIDM, RoleM, ULengthM,
// and UNameM. IPMI v2.0 rev 1.1 §13.31 and Table 13-13.
//
// Parameters:
//   - userKey: the 20-byte user key (K[UID]).
//
// Returns:
//   - []byte: the full-length HMAC.
func (h Handshake) RAKP3AuthCode(userKey []byte) []byte {
	mac := hmac.New(h.Suite.authHash(), userKey)
	write(mac, h.BMCRandom[:])
	writeSessionID(mac, h.ConsoleSessionID)
	h.writeUser(mac)

	return mac.Sum(nil)
}

// RAKP4ICV returns the Integrity Check Value of RAKP Message 4. It is an HMAC
// keyed with the SIK over RM, SIDC, and GUIDC. It is truncated to 12 bytes for
// RAKP-HMAC-SHA1 or 16 bytes for RAKP-HMAC-SHA256. IPMI v2.0 rev 1.1 §13.31,
// §13.28.1, §13.28.1b, and Table 13-14.
//
// Parameters:
//   - sik: the Session Integrity Key.
//
// Returns:
//   - []byte: the truncated HMAC.
func (h Handshake) RAKP4ICV(sik []byte) []byte {
	mac := hmac.New(h.Suite.authHash(), sik)
	write(mac, h.ConsoleRandom[:])
	writeSessionID(mac, h.BMCSessionID)
	write(mac, h.BMCGUID[:])

	return mac.Sum(nil)[:h.Suite.icvLength()]
}

// SIK returns the Session Integrity Key. It is an HMAC keyed with KG over RM,
// RC, RoleM, ULengthM, and UNameM. It is not truncated. IPMI v2.0 rev 1.1
// §13.31.
//
// With a default (all zero) BMC key the user key takes KG's place. The spec
// calls this a 'one-key' login.
//
// Parameters:
//   - kg: the 20-byte BMC key, or the user key for a one-key login.
//
// Returns:
//   - []byte: the SIK.
func (h Handshake) SIK(kg []byte) []byte {
	mac := hmac.New(h.Suite.authHash(), kg)
	write(mac, h.ConsoleRandom[:])
	write(mac, h.BMCRandom[:])
	h.writeUser(mac)

	return mac.Sum(nil)
}

// writeUser writes RoleM, ULengthM, and UNameM. The HMAC inputs of the RAKP
// Message 2 and 3 auth codes and of the SIK end with this tail. The RAKP
// Message 4 ICV does not use it.
//
// Parameters:
//   - mac: the HMAC being computed.
func (h Handshake) writeUser(mac hash.Hash) {
	//nolint:gosec // RAKP1 Marshal and UnmarshalRAKP1 limit user names to 16 bytes.
	write(mac, []byte{h.Role, byte(len(h.Username))})
	write(mac, []byte(h.Username))
}

// additionalKey returns K_N. It is an HMAC keyed with the SIK over N repeated
// 20 times. IPMI v2.0 rev 1.1 §13.32.
//
// Parameters:
//   - suite: the cipher suite whose authentication hash is used.
//   - sik: the Session Integrity Key.
//   - n: the constant's octet value.
//
// Returns:
//   - []byte: K_N.
func additionalKey(suite CipherSuite, sik []byte, n byte) []byte {
	mac := hmac.New(suite.authHash(), sik)
	write(mac, bytes.Repeat([]byte{n}, additionalKeyLength))

	return mac.Sum(nil)
}

// write adds data to a hash. A [hash.Hash] never returns an error from
// Write.
//
// Parameters:
//   - mac: the HMAC being computed.
//   - data: the bytes to add.
func write(mac hash.Hash, data []byte) {
	_, _ = mac.Write(data)
}

// writeSessionID writes a session ID least significant byte first. Every RAKP
// HMAC input orders it that way. IPMI v2.0 rev 1.1 §13.31.
//
// Parameters:
//   - mac: the HMAC being computed.
//   - id: the session ID.
func writeSessionID(mac hash.Hash, id uint32) {
	write(mac, binary.LittleEndian.AppendUint32(make([]byte, 0, sessionIDLength), id))
}
