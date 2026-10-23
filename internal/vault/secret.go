// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package vault

import (
	"context"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// Secret is one key of a secret in Vault. It is read again at each use. A
// rotation in Vault therefore reaches the next use.
type Secret struct {
	// client reads the secret.
	client *Client

	// ref names the secret and key.
	ref Ref
}

// Resolve reads the key's latest version.
//
// Parameters:
//   - ctx: cancellation and deadline.
//
// Returns:
//   - secret.Secret: the value.
//   - error: the read's failure.
func (s Secret) Resolve(ctx context.Context) (secret.Secret, error) {
	value, _, err := s.client.Read(ctx, s.ref)

	return value, err
}
