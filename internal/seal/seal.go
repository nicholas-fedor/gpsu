// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package seal

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// Key seals and opens secrets.
type Key struct {
	// aead seals and opens.
	aead cipher.AEAD

	// id identifies the key without revealing it.
	id string
}

// Keyring seals with its current key and opens with any of its keys.
type Keyring struct {
	// current seals new secrets.
	current *Key

	// keys are every key by ID. They include the current one.
	keys map[string]*Key
}

// Key derivation.
const (
	// MinMaterial is the fewest bytes a key file may hold.
	MinMaterial = 32

	// keyInfo binds the derived key to its use.
	keyInfo = "gpsu seal key v1"

	// idInfo binds the derived key ID to its use.
	idInfo = "gpsu seal key id v1"

	// keyLength is AES-256's key length.
	keyLength = 32

	// idLength is the key ID's length in bytes before hex encoding.
	idLength = 8
)

// Errors.
var (
	// ErrShortKey reports key material with fewer than [MinMaterial] bytes.
	ErrShortKey = errors.New("seal: key material is shorter than 32 bytes")

	// ErrUnknownKey reports a secret sealed under a key the keyring lacks.
	ErrUnknownKey = errors.New("seal: sealed under a key this keyring lacks")

	// ErrOpen reports a ciphertext that does not open. One example is a
	// ciphertext altered or copied onto another label.
	ErrOpen = errors.New("seal: ciphertext does not open")
)

// NewKey derives a key from key material such as a key file's contents.
//
// Parameters:
//   - material: the key material, at least [MinMaterial] bytes.
//
// Returns:
//   - *Key: the key.
//   - error: [ErrShortKey] for material that is too short.
func NewKey(material secret.Secret) (*Key, error) {
	if len(material.Reveal()) < MinMaterial {
		return nil, ErrShortKey
	}

	raw, err := hkdf.Key(sha256.New, []byte(material.Reveal()), nil, keyInfo, keyLength)
	if err != nil {
		return nil, fmt.Errorf("seal: derive key: %w", err)
	}

	id, err := hkdf.Key(sha256.New, []byte(material.Reveal()), nil, idInfo, idLength)
	if err != nil {
		return nil, fmt.Errorf("seal: derive key ID: %w", err)
	}

	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, fmt.Errorf("seal: %w", err)
	}

	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, fmt.Errorf("seal: %w", err)
	}

	return &Key{aead: aead, id: hex.EncodeToString(id)}, nil
}

// NewKeyring returns a keyring that seals with current and opens with every
// key given.
//
// Parameters:
//   - current: the key new secrets are sealed under.
//   - previous: keys that sealed older secrets.
//
// Returns:
//   - *Keyring: the keyring.
func NewKeyring(current *Key, previous ...*Key) *Keyring {
	keys := map[string]*Key{current.id: current}
	for _, key := range previous {
		keys[key.id] = key
	}

	return &Keyring{current: current, keys: keys}
}

// ID identifies the key without revealing it.
//
// Returns:
//   - string: the ID.
func (k *Key) ID() string {
	return k.id
}

// Current returns the ID of the key new secrets are sealed under.
//
// Returns:
//   - string: the ID.
func (r *Keyring) Current() string {
	return r.current.id
}

// Open opens a secret.
//
// Parameters:
//   - keyID: the ID of the key it was sealed under.
//   - sealed: the ciphertext.
//   - label: the label it was sealed with.
//
// Returns:
//   - secret.Secret: the secret.
//   - error: [ErrUnknownKey] or [ErrOpen].
func (r *Keyring) Open(keyID string, sealed []byte, label string) (secret.Secret, error) {
	key, ok := r.keys[keyID]
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrUnknownKey, keyID)
	}

	plain, err := key.aead.Open(nil, nil, sealed, []byte(label))
	if err != nil {
		return "", ErrOpen
	}

	return secret.Secret(plain), nil
}

// Seal seals a secret under the current key.
//
// Parameters:
//   - plain: the secret.
//   - label: binds the ciphertext to a place such as its row's stable ID.
//
// Returns:
//   - []byte: the ciphertext.
//   - string: the ID of the key it was sealed under.
func (r *Keyring) Seal(plain secret.Secret, label string) ([]byte, string) {
	//nolint:gosec // NewGCMWithRandomNonce draws its own random nonce, so none is passed.
	return r.current.aead.Seal(nil, nil, []byte(plain.Reveal()), []byte(label)), r.current.id
}
