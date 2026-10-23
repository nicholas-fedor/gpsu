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
	require.NoError(t, err, "a hash file's trailing newline is ignored")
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

// TestParseRejects covers each malformed hash and each parameter out of
// bounds.
func TestParseRejects(t *testing.T) {
	t.Parallel()

	const salt, key = "c2FsdHNhbHRzYWx0c2FsdA", "QKHrg5tayLGcN+Y0HVPNaBqykOVLUxlMkZycXE1uWRM"

	for name, test := range map[string]struct {
		want    error
		encoded string
	}{
		"empty":          {encoded: "", want: ErrMalformed},
		"argon2i":        {encoded: "$argon2i$v=19$m=19456,t=2,p=1$" + salt + "$" + key, want: ErrMalformed},
		"bcrypt":         {encoded: "$2b$12$abcdefghijklmnopqrstuuabcdefghijklmnopqrstuvwxyz01234", want: ErrMalformed},
		"old version":    {encoded: "$argon2id$v=16$m=19456,t=2,p=1$" + salt + "$" + key, want: ErrMalformed},
		"no version":     {encoded: "$argon2id$m=19456,t=2,p=1$" + salt + "$" + key, want: ErrMalformed},
		"reordered":      {encoded: "$argon2id$v=19$t=2,m=19456,p=1$" + salt + "$" + key, want: ErrMalformed},
		"extra field":    {encoded: "$argon2id$v=19$m=19456,t=2,p=1,k=1$" + salt + "$" + key, want: ErrMalformed},
		"bad number":     {encoded: "$argon2id$v=19$m=lots,t=2,p=1$" + salt + "$" + key, want: ErrMalformed},
		"padded salt":    {encoded: "$argon2id$v=19$m=19456,t=2,p=1$" + salt + "==$" + key, want: ErrMalformed},
		"bad key":        {encoded: "$argon2id$v=19$m=19456,t=2,p=1$" + salt + "$!!", want: ErrMalformed},
		"weak memory":    {encoded: "$argon2id$v=19$m=4096,t=2,p=1$" + salt + "$" + key, want: ErrParameters},
		"huge memory":    {encoded: "$argon2id$v=19$m=4194304,t=2,p=1$" + salt + "$" + key, want: ErrParameters},
		"no passes":      {encoded: "$argon2id$v=19$m=19456,t=0,p=1$" + salt + "$" + key, want: ErrParameters},
		"many passes":    {encoded: "$argon2id$v=19$m=19456,t=100,p=1$" + salt + "$" + key, want: ErrParameters},
		"many lanes":     {encoded: "$argon2id$v=19$m=19456,t=2,p=64$" + salt + "$" + key, want: ErrParameters},
		"short salt":     {encoded: "$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$" + key, want: ErrParameters},
		"short key":      {encoded: "$argon2id$v=19$m=19456,t=2,p=1$" + salt + "$QKHrg5ta", want: ErrParameters},
		"missing fields": {encoded: "$argon2id$v=19$m=19456,t=2,p=1$" + salt, want: ErrMalformed},
	} {
		_, err := Parse(test.encoded)
		require.ErrorIs(t, err, test.want, name)
	}
}
