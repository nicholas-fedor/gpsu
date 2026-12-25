// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rmcpplus

import (
	"encoding/hex"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// rakpVector is the expected output of every RAKP computation for one suite.
// The inputs are those of [vectorHandshake].
type rakpVector struct {
	// suite is the cipher suite.
	suite CipherSuite

	// rakp2, rakp3, sik, rakp4, k1, and k2 are hex-encoded expected values.
	rakp2, rakp3, sik, rakp4, k1, k2 string
}

// rakpVectors were computed independently from the formulas of IPMI v2.0 rev
// 1.1 §13.31 and §13.32. The computation used Python's standard hmac and
// hashlib modules. The vectors therefore do not share a bug with this package.
var rakpVectors = []rakpVector{
	{
		suite: Suite3,
		rakp2: "2dbe65cee3589ae4ddd88972f359083b1e3275c3",
		rakp3: "83b5cad8a79bb99a2b12529e7b6a6fcf6da977b2",
		sik:   "1b1a689fd1a07dd992293de538193a5008e7bbe8",
		rakp4: "f1db8a3070e6b37222cbee44",
		k1:    "ad4b5a85bce3a0335bd9c2936d93cbe7c4aac234",
		k2:    "60684e30baa306dd0d4ef1cdce0042f0c0e37b7b",
	},
	{
		suite: Suite17,
		rakp2: "faf6b918701461def56aa31c612f0cdb42709933d1da0c9116b6d1453297589a",
		rakp3: "843cb33e1b4cfaac81f9246ea9cdbbf70bd275b7da63adafefe2bbf600062075",
		sik:   "c43af175c62669feb256e109e6e8dc1128b4acadfc615109849668447ac61ebf",
		rakp4: "af8b21227aef4730aace435570e259e7",
		k1:    "af54763196687d8d73d3f14975a9bf13cf00425e2b18f2733cd8e967245eb58c",
		k2:    "22a768120ff272fd242f3bc6e36f9af7964c98488f134a2eaf9dfb4797474ba4",
	},
}

// vectorHandshake returns the handshake the vectors were computed for. The
// user is "gpsu" with role 14h (administrator, name-only lookup). RM is 10h to
// 1Fh and RC is 20h to 2Fh. GUID is 30h to 3Fh. SIDM is 11223344h and SIDC
// is A1B2C3D4h.
//
// Parameters:
//   - suite: the cipher suite.
//
// Returns:
//   - Handshake: the handshake.
func vectorHandshake(suite CipherSuite) Handshake {
	handshake := Handshake{
		Username:         "gpsu",
		Suite:            suite,
		ConsoleRandom:    [RandomLength]byte{},
		BMCRandom:        [RandomLength]byte{},
		BMCGUID:          ipmi.GUID{},
		ConsoleSessionID: 0x11223344,
		BMCSessionID:     0xA1B2C3D4,
		Role:             0x14,
	}

	for i := range RandomLength {
		handshake.ConsoleRandom[i] = byte(0x10 + i)
		handshake.BMCRandom[i] = byte(0x20 + i)
		handshake.BMCGUID[i] = byte(0x30 + i)
	}

	return handshake
}

// TestHandshakeVectors covers every RAKP computation of both suites against
// the independent vectors.
func TestHandshakeVectors(t *testing.T) {
	t.Parallel()

	for _, vector := range rakpVectors {
		t.Run(vector.suite.String(), func(t *testing.T) {
			t.Parallel()

			userKey, err := UserKey("calvin")
			require.NoError(t, err)

			handshake := vectorHandshake(vector.suite)
			sik := handshake.SIK(userKey)

			assert.Equal(t, vector.rakp2, hex.EncodeToString(handshake.RAKP2AuthCode(userKey)))
			assert.Equal(t, vector.rakp3, hex.EncodeToString(handshake.RAKP3AuthCode(userKey)))
			assert.Equal(t, vector.sik, hex.EncodeToString(sik))
			assert.Equal(t, vector.rakp4, hex.EncodeToString(handshake.RAKP4ICV(sik)))
			assert.Equal(t, vector.k1, hex.EncodeToString(additionalKey(vector.suite, sik, constantK1)))
			assert.Equal(t, vector.k2, hex.EncodeToString(additionalKey(vector.suite, sik, constantK2)))
		})
	}
}

// TestUserKey covers zero padding to 20 bytes and the 20-byte limit of IPMI
// v2.0 rev 1.1 §13.33.
func TestUserKey(t *testing.T) {
	t.Parallel()

	key, err := UserKey("calvin")
	require.NoError(t, err)
	assert.Len(t, key, KeyLength)
	assert.Equal(t, append([]byte("calvin"), make([]byte, KeyLength-len("calvin"))...), key)

	_, err = UserKey(strings.Repeat("x", KeyLength))
	require.NoError(t, err)

	_, err = UserKey(strings.Repeat("x", KeyLength+1))
	require.ErrorIs(t, err, ErrKeyTooLong)
}

// TestLookupSuite covers the two supported suites and the rejection of every
// other suite. The rejected suites include the unencrypted ones a BMC might
// offer.
func TestLookupSuite(t *testing.T) {
	t.Parallel()

	suite, err := LookupSuite(3)
	require.NoError(t, err)
	assert.Equal(t, Suite3, suite)

	suite, err = LookupSuite(17)
	require.NoError(t, err)
	assert.Equal(t, Suite17, suite)

	_, err = LookupSuite(0)
	require.ErrorIs(t, err, ErrUnsupportedSuite)

	suite, err = LookupAlgorithms(Suite17.Algorithms)
	require.NoError(t, err)
	assert.Equal(t, Suite17, suite)

	_, err = LookupAlgorithms(Algorithms{Auth: AuthHMACSHA1, Integrity: IntegrityHMACSHA196, Confidentiality: 0})
	require.ErrorIs(t, err, ErrUnsupportedSuite)
}
