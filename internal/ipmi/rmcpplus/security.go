// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rmcpplus

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"fmt"
	"io"
	"slices"
)

// SessionKeys signs and encrypts the packets of an active session.
//
// K1 keys the integrity algorithm and the first 16 bytes of K2 key
// AES-CBC-128. IPMI v2.0 rev 1.1 §13.28.4, §13.29.2, and §13.32.
type SessionKeys struct {
	// block is the AES-128 cipher keyed with K2.
	block cipher.Block

	// k1 keys the integrity HMAC.
	k1 []byte

	// suite is the negotiated cipher suite.
	suite CipherSuite
}

// AES-CBC-128 layout. IPMI v2.0 rev 1.1 §13.29, Table 13-20.
const (
	// aesKeyLength is the AES-128 key length taken from K2.
	aesKeyLength = 16
)

// NewSessionKeys derives K1 and K2 from the Session Integrity Key.
//
// Parameters:
//   - suite: the negotiated cipher suite.
//   - sik: the Session Integrity Key from the RAKP exchange.
//
// Returns:
//   - *SessionKeys: the keys for the session.
func NewSessionKeys(suite CipherSuite, sik []byte) *SessionKeys {
	k2 := additionalKey(suite, sik, constantK2)

	// aes.NewCipher fails only for a key length other than 16, 24, or 32. K2
	// is at least 20 bytes long, so its first 16 bytes always work.
	block, _ := aes.NewCipher(k2[:aesKeyLength]) //nolint:errcheck // The key length is always valid.

	return &SessionKeys{
		block: block,
		k1:    additionalKey(suite, sik, constantK1),
		suite: suite,
	}
}

// authCode returns the truncated integrity HMAC of a packet's signed range.
// IPMI v2.0 rev 1.1 §13.28.4.
//
// Parameters:
//   - data: the packet from the Auth Type / Format field through Next Header.
//
// Returns:
//   - []byte: the AuthCode.
func (k *SessionKeys) authCode(data []byte) []byte {
	mac := hmac.New(k.suite.integrityHash(), k.k1)
	mac.Write(data)

	return mac.Sum(nil)[:k.suite.authCodeLength()]
}

// decrypt reverses encrypt and checks the confidentiality pad.
//
// IPMI v2.0 rev 1.1 Table 13-20 gives a pad length of 0 to 15, but a BMC
// whose AES-CBC implementation always pads sends 16 when the payload is
// already aligned. A pad of 16 is accepted, and every pad byte is
// still checked.
//
// Parameters:
//   - payload: the IV followed by the ciphertext.
//
// Returns:
//   - []byte: the plain text payload.
//   - error: [ErrMalformedPacket] for a length that is not whole blocks, or
//     [ErrIntegrity] for a pad that does not follow Table 13-20.
func (k *SessionKeys) decrypt(payload []byte) ([]byte, error) {
	blockSize := k.block.BlockSize()
	if len(payload) < 2*blockSize || len(payload)%blockSize != 0 {
		return nil, fmt.Errorf("%w: %d-byte encrypted payload", ErrMalformedPacket, len(payload))
	}

	plain := slices.Clone(payload[blockSize:])
	cipher.NewCBCDecrypter(k.block, payload[:blockSize]).CryptBlocks(plain, plain)

	pad := int(plain[len(plain)-1])
	if pad > blockSize || pad+1 > len(plain) {
		return nil, fmt.Errorf("%w: confidentiality pad length %d", ErrIntegrity, pad)
	}

	data := len(plain) - pad - 1
	for i, b := range plain[data : data+pad] {
		if int(b) != i+1 {
			return nil, fmt.Errorf("%w: confidentiality pad byte %d is 0x%02X", ErrIntegrity, i, b)
		}
	}

	return plain[:data], nil
}

// encrypt returns an AES-CBC-128 encrypted payload. A random IV comes first.
// The ciphertext follows. It covers the payload, the confidentiality pad 01h,
// 02h, ..., and the pad length. IPMI v2.0 rev 1.1 §13.29, Table 13-20.
//
// Parameters:
//   - payload: the plain text payload.
//   - random: the source of the IV.
//
// Returns:
//   - []byte: the IV followed by the ciphertext.
//   - error: a failure to read the IV.
func (k *SessionKeys) encrypt(payload []byte, random io.Reader) ([]byte, error) {
	blockSize := k.block.BlockSize()
	pad := (blockSize - (len(payload)+1)%blockSize) % blockSize

	sealed := slices.Grow(slices.Clone(payload), pad+1)

	for i := range pad {
		sealed = append(sealed, byte(i+1))
	}

	sealed = append(sealed, byte(pad)) //nolint:gosec // pad is below the 16-byte block size.

	var iv [aes.BlockSize]byte

	_, err := io.ReadFull(random, iv[:])
	if err != nil {
		return nil, fmt.Errorf("rmcpplus: read IV: %w", err)
	}

	cipher.NewCBCEncrypter(k.block, iv[:]).CryptBlocks(sealed, sealed)

	return append(iv[:], sealed...), nil
}
