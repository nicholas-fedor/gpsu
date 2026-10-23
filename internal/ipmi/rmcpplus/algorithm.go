// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rmcpplus

import (
	"crypto/sha1" //nolint:gosec // IPMI v2.0 §13.28.1 mandates HMAC-SHA1 for cipher suite 3.
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
)

// AuthAlgorithm is an RMCP+ authentication algorithm number.
//
// See IPMI v2.0 rev 1.1 §13.28, Table 13-17.
type AuthAlgorithm uint8

// IntegrityAlgorithm is an RMCP+ integrity algorithm number.
//
// See IPMI v2.0 rev 1.1 §13.28.4, Table 13-18.
type IntegrityAlgorithm uint8

// ConfidentialityAlgorithm is an RMCP+ confidentiality algorithm number.
//
// See IPMI v2.0 rev 1.1 §13.28.5, Table 13-19.
type ConfidentialityAlgorithm uint8

// Algorithms is one authentication, integrity, and confidentiality algorithm.
// An Open Session Request proposes them. Its response selects them.
type Algorithms struct {
	// Auth is the authentication algorithm used by the RAKP exchange.
	Auth AuthAlgorithm

	// Integrity is the algorithm that signs session messages.
	Integrity IntegrityAlgorithm

	// Confidentiality is the algorithm that encrypts session payloads.
	Confidentiality ConfidentialityAlgorithm
}

// CipherSuite is a numbered set of algorithms a BMC can offer.
//
// See IPMI v2.0 rev 1.1 §22.15.2, "Cipher Suite IDs", Table 22-20.
type CipherSuite struct {
	// Algorithms are the suite's three algorithms.
	Algorithms

	// ID is the cipher suite ID.
	ID uint8
}

// Algorithm numbers gpsu uses. IPMI v2.0 rev 1.1 Tables 13-17, 13-18, and
// 13-19.
const (
	// AuthHMACSHA1 is RAKP-HMAC-SHA1. IPMI v2.0 rev 1.1 §13.28.1.
	AuthHMACSHA1 AuthAlgorithm = 0x01

	// AuthHMACSHA256 is RAKP-HMAC-SHA256. IPMI v2.0 rev 1.1 §13.28.1b.
	AuthHMACSHA256 AuthAlgorithm = 0x03

	// IntegrityHMACSHA196 is HMAC-SHA1-96. IPMI v2.0 rev 1.1 §13.28.4.
	IntegrityHMACSHA196 IntegrityAlgorithm = 0x01

	// IntegrityHMACSHA256128 is HMAC-SHA256-128. IPMI v2.0 rev 1.1 §13.28.4.
	IntegrityHMACSHA256128 IntegrityAlgorithm = 0x04

	// ConfidentialityAESCBC128 is AES-CBC-128. IPMI v2.0 rev 1.1 §13.29.
	ConfidentialityAESCBC128 ConfidentialityAlgorithm = 0x01
)

// Truncated lengths of the HMAC outputs. IPMI v2.0 rev 1.1 §13.28.1,
// §13.28.1b, and §13.28.4.
const (
	// sha196Length is the length of HMAC-SHA1-96 in bytes. Suite 3 uses it
	// for the RAKP Message 4 integrity check value and the session AuthCode.
	sha196Length = 12

	// sha256128Length is the length of HMAC-SHA256-128 in bytes. Suite 17
	// uses it for the same fields.
	sha256128Length = 16
)

// Cipher suite IDs gpsu supports. IPMI v2.0 rev 1.1 §22.15.2, Table 22-20.
const (
	// suite3ID is the ID of [Suite3].
	suite3ID uint8 = 3

	// suite17ID is the ID of [Suite17].
	suite17ID uint8 = 17
)

// Cipher suites gpsu supports. IPMI v2.0 rev 1.1 §22.15.2, Table 22-20.
var (
	// Suite3 is RAKP-HMAC-SHA1, HMAC-SHA1-96, and AES-CBC-128.
	Suite3 = CipherSuite{
		Auth:            AuthHMACSHA1,
		Integrity:       IntegrityHMACSHA196,
		Confidentiality: ConfidentialityAESCBC128,
		ID:              suite3ID,
	}

	// Suite17 is RAKP-HMAC-SHA256, HMAC-SHA256-128, and AES-CBC-128.
	Suite17 = CipherSuite{
		Auth:            AuthHMACSHA256,
		Integrity:       IntegrityHMACSHA256128,
		Confidentiality: ConfidentialityAESCBC128,
		ID:              suite17ID,
	}
)

// ErrUnsupportedSuite reports a cipher suite or algorithm gpsu does not
// implement.
var ErrUnsupportedSuite = errors.New("rmcpplus: unsupported cipher suite")

// LookupSuite returns a supported cipher suite by ID.
//
// Parameters:
//   - id: the cipher suite ID.
//
// Returns:
//   - CipherSuite: the suite.
//   - error: [ErrUnsupportedSuite] for any suite other than 3 or 17.
func LookupSuite(id uint8) (CipherSuite, error) {
	for _, suite := range []CipherSuite{Suite17, Suite3} {
		if suite.ID == id {
			return suite, nil
		}
	}

	return CipherSuite{}, fmt.Errorf("%w: %d", ErrUnsupportedSuite, id)
}

// LookupAlgorithms returns the supported cipher suite with the given
// algorithms.
//
// Parameters:
//   - algorithms: the algorithms to match.
//
// Returns:
//   - CipherSuite: the suite.
//   - error: [ErrUnsupportedSuite] when no supported suite matches.
func LookupAlgorithms(algorithms Algorithms) (CipherSuite, error) {
	for _, suite := range []CipherSuite{Suite17, Suite3} {
		if suite.Algorithms == algorithms {
			return suite, nil
		}
	}

	return CipherSuite{}, fmt.Errorf("%w: algorithms %+v", ErrUnsupportedSuite, algorithms)
}

// String names the cipher suite by its ID.
//
// Returns:
//   - string: such as "cipher suite 17".
func (s CipherSuite) String() string {
	return fmt.Sprintf("cipher suite %d", s.ID)
}

// authCodeLength returns the length of a session packet's AuthCode. IPMI
// v2.0 rev 1.1 §13.28.4.
//
// Returns:
//   - int: 12 for HMAC-SHA1-96, 16 for HMAC-SHA256-128.
func (a Algorithms) authCodeLength() int {
	if a.Integrity == IntegrityHMACSHA256128 {
		return sha256128Length
	}

	return sha196Length
}

// authHash returns the hash the authentication algorithm uses for its HMACs,
// the SIK, and the additional keying material.
//
// Returns:
//   - func() [hash.Hash]: SHA-1 for suite 3, SHA-256 for suite 17.
func (a Algorithms) authHash() func() hash.Hash {
	if a.Auth == AuthHMACSHA256 {
		return sha256.New
	}

	return sha1.New
}

// icvLength returns the length of the RAKP Message 4 integrity check value.
// IPMI v2.0 rev 1.1 §13.28.1 and §13.28.1b.
//
// Returns:
//   - int: 12 for RAKP-HMAC-SHA1, 16 for RAKP-HMAC-SHA256.
func (a Algorithms) icvLength() int {
	if a.Auth == AuthHMACSHA256 {
		return sha256128Length
	}

	return sha196Length
}

// integrityHash returns the hash the integrity algorithm uses for AuthCodes.
//
// Returns:
//   - func() [hash.Hash]: SHA-1 for HMAC-SHA1-96, SHA-256 for HMAC-SHA256-128.
func (a Algorithms) integrityHash() func() hash.Hash {
	if a.Integrity == IntegrityHMACSHA256128 {
		return sha256.New
	}

	return sha1.New
}
