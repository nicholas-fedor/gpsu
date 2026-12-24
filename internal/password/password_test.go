// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package password

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// Hashes made by the reference argon2 command. It is an independent
// implementation.
const (
	// referenceHash is "correct horse battery staple" with the salt
	// "saltsaltsaltsalt", 2 passes, 19 MiB, and 1 lane.
	referenceHash = "$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$QKHrg5tayLGcN+Y0HVPNaBqykOVLUxlMkZycXE1uWRM"

	// composedHash is "Ångström température" in NFC with a 16-byte key.
	composedHash = "$argon2id$v=19$m=19456,t=1,p=2$MDEyMzQ1Njc4OWFiY2RlZg$KbEZ99tyV+vjBPKwYoxKxQ"
)

// TestParseVerifyReference covers hashes from the reference implementation.
// The right password matches. Any other does not. A password typed in
// decomposed form matches a hash of its composed form.
func TestParseVerifyReference(t *testing.T) {
	t.Parallel()

	hash, err := Parse(referenceHash)
	require.NoError(t, err)
	assert.True(t, hash.Verify("correct horse battery staple"))
	assert.False(t, hash.Verify("correct horse battery stapler"))
	assert.False(t, hash.Verify(""))
	assert.Equal(t, referenceHash, hash.String(), "a parsed hash encodes back unchanged")

	composed, err := Parse(composedHash + "\n")
	require.NoError(t, err, "a trailing newline is ignored")
	assert.True(t, composed.Verify("Ångström température"))
	assert.True(t, composed.Verify("Ångström température"), "NFD input is normalized")
}

// TestNew covers hashing a new password. It verifies with the password and
// with nothing else. Two hashes of one password differ by their salt. A
// password out of length bounds is refused.
func TestNew(t *testing.T) {
	t.Parallel()

	password := secret.Secret("a long enough passphrase")

	hash, err := New(password)
	require.NoError(t, err)
	assert.True(t, hash.Verify(password))
	assert.False(t, hash.Verify("a long enough passphrasE"))
	assert.True(t, strings.HasPrefix(hash.String(), "$argon2id$v=19$m=65536,t=3,p=4$"), hash.String())

	parsed, err := Parse(hash.String())
	require.NoError(t, err)
	assert.True(t, parsed.Verify(password), "the encoded hash round trips")

	other, err := New(password)
	require.NoError(t, err)
	assert.NotEqual(t, hash.String(), other.String(), "each hash has its own salt")

	_, err = New("fourteen chars")
	require.ErrorIs(t, err, ErrTooShort)

	_, err = New(secret.Secret(strings.Repeat("x", MaxLength+1)))
	require.ErrorIs(t, err, ErrTooLong)
}

// TestCheck covers the length rules. Length counts characters after NFKC
// rather than bytes. A decomposed accent therefore counts once.
func TestCheck(t *testing.T) {
	t.Parallel()

	normalized, err := Check(secret.Secret("é" + strings.Repeat("x", MinLength-1)))
	require.NoError(t, err)
	assert.Equal(t, "é"+strings.Repeat("x", MinLength-1), normalized)

	_, err = Check(secret.Secret("é" + strings.Repeat("x", MinLength-2)))
	require.ErrorIs(t, err, ErrTooShort)

	_, err = Check(secret.Secret(strings.Repeat("é", MaxLength)))
	require.NoError(t, err)
}

// TestVerifyLimits covers what Verify refuses without hashing: an empty hash
// and a password longer than [MaxLength].
func TestVerifyLimits(t *testing.T) {
	t.Parallel()

	assert.False(t, Hash{}.Verify("anything"))

	hash, err := Parse(referenceHash)
	require.NoError(t, err)
	assert.False(t, hash.Verify(secret.Secret(strings.Repeat("x", MaxLength+1))))
}

// TestParseRejects covers each malformed hash. A parameter past 32 bits is
// malformed too.
func TestParseRejects(t *testing.T) {
	t.Parallel()

	const salt, key = "c2FsdHNhbHRzYWx0c2FsdA", "QKHrg5tayLGcN+Y0HVPNaBqykOVLUxlMkZycXE1uWRM"

	for name, encoded := range map[string]string{
		"empty":             "",
		"argon2i":           "$argon2i$v=19$m=19456,t=2,p=1$" + salt + "$" + key,
		"bcrypt":            "$2b$12$abcdefghijklmnopqrstuuabcdefghijklmnopqrstuvwxyz01234",
		"old version":       "$argon2id$v=16$m=19456,t=2,p=1$" + salt + "$" + key,
		"no version":        "$argon2id$m=19456,t=2,p=1$" + salt + "$" + key,
		"reordered":         "$argon2id$v=19$t=2,m=19456,p=1$" + salt + "$" + key,
		"unnamed parameter": "$argon2id$v=19$19456,t=2,p=1$" + salt + "$" + key,
		"missing parameter": "$argon2id$v=19$m=19456,t=2$" + salt + "$" + key,
		"extra parameter":   "$argon2id$v=19$m=19456,t=2,p=1,k=1$" + salt + "$" + key,
		"bad number":        "$argon2id$v=19$m=lots,t=2,p=1$" + salt + "$" + key,
		"past 32 bits":      "$argon2id$v=19$m=19456,t=2,p=4294967297$" + salt + "$" + key,
		"padded salt":       "$argon2id$v=19$m=19456,t=2,p=1$" + salt + "==$" + key,
		"bad key":           "$argon2id$v=19$m=19456,t=2,p=1$" + salt + "$!!",
		"missing fields":    "$argon2id$v=19$m=19456,t=2,p=1$" + salt,
	} {
		_, err := Parse(encoded)
		require.ErrorIs(t, err, ErrMalformed, name)
	}
}

// TestParseBounds covers each parameter at its bounds and just past them. The
// salt and the key are given by their length in bytes. A parallelism of 257
// would read as 1 in 8 bits.
func TestParseBounds(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		want       error
		parameters string
		salt, key  int
	}{
		{parameters: "m=19456,t=1,p=1", salt: 16, key: 16, want: nil},
		{parameters: "m=1048576,t=16,p=16", salt: 64, key: 64, want: nil},
		{parameters: "m=19455,t=1,p=1", salt: 16, key: 16, want: ErrParameters},
		{parameters: "m=1048577,t=1,p=1", salt: 16, key: 16, want: ErrParameters},
		{parameters: "m=19456,t=0,p=1", salt: 16, key: 16, want: ErrParameters},
		{parameters: "m=19456,t=17,p=1", salt: 16, key: 16, want: ErrParameters},
		{parameters: "m=19456,t=1,p=0", salt: 16, key: 16, want: ErrParameters},
		{parameters: "m=19456,t=1,p=17", salt: 16, key: 16, want: ErrParameters},
		{parameters: "m=19456,t=1,p=257", salt: 16, key: 16, want: ErrParameters},
		{parameters: "m=19456,t=1,p=1", salt: 15, key: 16, want: ErrParameters},
		{parameters: "m=19456,t=1,p=1", salt: 65, key: 16, want: ErrParameters},
		{parameters: "m=19456,t=1,p=1", salt: 16, key: 15, want: ErrParameters},
		{parameters: "m=19456,t=1,p=1", salt: 16, key: 65, want: ErrParameters},
	} {
		encoded := "$argon2id$v=19$" + test.parameters + "$" + encoding.EncodeToString(make([]byte, test.salt)) +
			"$" + encoding.EncodeToString(make([]byte, test.key))

		hash, err := Parse(encoded)
		require.ErrorIs(t, err, test.want, encoded)

		if err == nil {
			assert.Equal(t, encoded, hash.String())
		}
	}
}
