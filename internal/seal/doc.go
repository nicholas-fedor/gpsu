// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package seal encrypts small secrets that gpsu keeps in its database such
// as the URLs of notification targets set in the web UI. A copy of the
// database or a backup of it then holds no usable secret without the key.
//
// It uses AES-256-GCM from the standard library. Each secret gets a random
// nonce. The key comes from a key file of at least 32 random bytes through
// HKDF-SHA256. Each sealed secret is bound to a label such as its row's
// stable ID. A ciphertext copied onto another row therefore does not open.
// Each key has a short ID derived from it. That ID is stored beside each
// ciphertext. A [Keyring] opens secrets sealed under its current key or a
// previous one. That way a key can be rotated.
package seal
