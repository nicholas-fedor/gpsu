// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package seal

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// newTestKey derives a key from material repeated to 32 bytes.
//
// Parameters:
//   - t: the test.
//   - seed: the material's pattern.
//
// Returns:
//   - *Key: the key.
func newTestKey(t *testing.T, seed string) *Key {
	t.Helper()

	key, err := NewKey(secret.Secret(strings.Repeat(seed, MinMaterial)))
	require.NoError(t, err)

	return key
}

// TestSealOpen covers a round trip. The ciphertext hides the secret. It
// differs each time. It opens only with its own label.
func TestSealOpen(t *testing.T) {
	t.Parallel()

	ring := NewKeyring(newTestKey(t, "a"))

	sealed, keyID := ring.Seal("gotify://gotify.lan/token", "target-1")
	again, _ := ring.Seal("gotify://gotify.lan/token", "target-1")

	assert.Equal(t, ring.Current(), keyID)
	assert.False(t, bytes.Contains(sealed, []byte("token")))
	assert.NotEqual(t, sealed, again, "each seal has its own nonce")

	opened, err := ring.Open(keyID, sealed, "target-1")
	require.NoError(t, err)
	assert.Equal(t, secret.Secret("gotify://gotify.lan/token"), opened)

	_, err = ring.Open(keyID, sealed, "target-2")
	require.ErrorIs(t, err, ErrOpen, "a ciphertext copied onto another row does not open")

	sealed[len(sealed)-1] ^= 1

	_, err = ring.Open(keyID, sealed, "target-1")
	require.ErrorIs(t, err, ErrOpen)
}

// TestKeyring covers rotation. A secret sealed under a previous key still
// opens. One sealed under a key the keyring lacks does not.
func TestKeyring(t *testing.T) {
	t.Parallel()

	old, current, other := newTestKey(t, "o"), newTestKey(t, "c"), newTestKey(t, "x")
	assert.NotEqual(t, old.ID(), current.ID())

	sealed, keyID := NewKeyring(old).Seal("secret", "row")

	opened, err := NewKeyring(current, old).Open(keyID, sealed, "row")
	require.NoError(t, err)
	assert.Equal(t, secret.Secret("secret"), opened)

	_, err = NewKeyring(current, other).Open(keyID, sealed, "row")
	require.ErrorIs(t, err, ErrUnknownKey)
}

// TestNewKey covers key material that is too short. It also covers the same
// material giving the same key ID.
func TestNewKey(t *testing.T) {
	t.Parallel()

	_, err := NewKey(secret.Secret(strings.Repeat("a", MinMaterial-1)))
	require.ErrorIs(t, err, ErrShortKey)

	first, second := newTestKey(t, "a"), newTestKey(t, "a")
	assert.Equal(t, first.ID(), second.ID())
	assert.Len(t, newTestKey(t, "a").ID(), 2*idLength)
}
