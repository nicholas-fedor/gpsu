// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package inventory

import (
	"context"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// sealedPassword reads a server's sealed password from the store at each
// login. A password changed in gpsu therefore reaches the next login.
type sealedPassword struct {
	// store keeps the server.
	store Store

	// keys open the password.
	keys *seal.Keyring

	// name is the server's name.
	name string
}

// sealPrefix starts the label each sealed password is bound to. The label
// ends with the server's name. A password sealed for one server therefore
// cannot open as another's.
const sealPrefix = "server:"

var _ lanplus.Credential = sealedPassword{}

// Resolve reads and opens the password.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - secret.Secret: the password.
//   - error: a failed query, or a password its key cannot open.
func (p sealedPassword) Resolve(ctx context.Context) (secret.Secret, error) {
	row, err := p.store.Server(ctx, p.name)
	if err != nil {
		return "", fmt.Errorf("inventory: read the password: %w", err)
	}

	password, err := p.keys.Open(row.KeyID, row.SealedPassword, sealPrefix+p.name)
	if err != nil {
		return "", fmt.Errorf("inventory: open the password: %w", err)
	}

	return password, nil
}

// credential returns what resolves a server's password at each login.
//
// Parameters:
//   - settings: the server's settings.
//   - name: the server's name.
//
// Returns:
//   - lanplus.Credential: the credential.
//   - error: [ErrPassword] when gpsu cannot reach the password.
//
//nolint:ireturn // The password comes from Vault or from the store.
func (s *Service) credential(settings *config.Server, name string) (lanplus.Credential, error) {
	if settings.PasswordVault != nil {
		if s.cfg.Secrets == nil {
			return nil, fmt.Errorf("%w: the password is in Vault, and gpsu has no vault block", ErrPassword)
		}

		return s.cfg.Secrets.Secret(settings.PasswordVault.Ref()), nil
	}

	if s.cfg.Keys == nil {
		return nil, fmt.Errorf("%w: the password is sealed, and gpsu has no seal key", ErrPassword)
	}

	return sealedPassword{store: s.cfg.Store, keys: s.cfg.Keys, name: name}, nil
}

// passwordOf decides where a server's password lives. A password in Vault
// keeps nothing sealed. A typed password is sealed under the current key. A
// change without a password keeps the one sealed before.
//
// Parameters:
//   - settings: the server's new settings.
//   - password: the typed password, or "".
//   - existing: the stored server, or nil for a new one.
//
// Returns:
//   - string: the key the password is sealed under, or "".
//   - []byte: the sealed password, or nil for a password in Vault.
//   - error: [ErrPassword] describing what is wrong.
func (s *Service) passwordOf(
	settings *config.Server, password secret.Secret, existing *store.Server,
) (string, []byte, error) {
	if settings.PasswordVault != nil {
		return "", nil, s.inVault(password)
	}

	switch {
	case password != "" && s.cfg.Keys == nil:
		return "", nil, fmt.Errorf("%w: gpsu has no seal key to keep the password with", ErrPassword)
	case password != "":
		sealed, keyID := s.cfg.Keys.Seal(password, sealPrefix+settings.Name)

		return keyID, sealed, nil
	case existing != nil && existing.SealedPassword != nil:
		return existing.KeyID, existing.SealedPassword, nil
	default:
		return "", nil, fmt.Errorf("%w: a password or a key in Vault is needed", ErrPassword)
	}
}

// inVault checks a password named in Vault.
//
// Parameters:
//   - password: the typed password. It must be "".
//
// Returns:
//   - error: [ErrPassword] for a typed password too, or for gpsu without
//     Vault.
func (s *Service) inVault(password secret.Secret) error {
	switch {
	case password != "":
		return fmt.Errorf("%w: give a password or a key in Vault, not both", ErrPassword)
	case s.cfg.Secrets == nil:
		return fmt.Errorf("%w: the password is in Vault, and gpsu has no vault block", ErrPassword)
	default:
		return nil
	}
}

// reseal seals a password again under the current key when a previous key
// sealed it.
//
// Parameters:
//   - ctx: cancellation.
//   - row: the stored server. Its password and key change in place.
//
// Returns:
//   - error: a password its key cannot open, or a failed statement.
func (s *Service) reseal(ctx context.Context, row *store.Server) error {
	if row.SealedPassword == nil || s.cfg.Keys == nil || row.KeyID == s.cfg.Keys.Current() {
		return nil
	}

	password, err := s.cfg.Keys.Open(row.KeyID, row.SealedPassword, sealPrefix+row.Name)
	if err != nil {
		return fmt.Errorf("inventory: open the password: %w", err)
	}

	sealed, keyID := s.cfg.Keys.Seal(password, sealPrefix+row.Name)
	resealed := *row

	resealed.SealedPassword, resealed.KeyID = sealed, keyID

	err = s.cfg.Store.UpdateServer(ctx, &resealed)
	if err != nil {
		return fmt.Errorf("inventory: %w", err)
	}

	*row = resealed

	return nil
}
