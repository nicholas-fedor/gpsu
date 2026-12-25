// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package inventory

import (
	"context"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// sealedPassword opens a server's sealed password at each login. It stays the one
// the login was made with. A changed server gets a new login. The earlier one may
// still have to hand the fans back. It never uses a password entered for the new one.
type sealedPassword struct {
	// keys open the password.
	keys *seal.Keyring

	// server is the server's name.
	server string

	// keyID is the key that sealed the password.
	keyID string

	// sealed is the sealed password.
	sealed []byte
}

// sealPrefix starts the label each sealed password is bound to. The label
// ends with the server's name. A password sealed for one server therefore
// cannot open as another's.
const sealPrefix = "server:"

var _ lanplus.Credential = sealedPassword{}

// Resolve opens the password.
//
// Returns:
//   - secret.Secret: the password.
//   - error: a password its key cannot open.
func (p sealedPassword) Resolve(context.Context) (secret.Secret, error) {
	password, err := p.keys.Open(p.keyID, p.sealed, sealPrefix+p.server)
	if err != nil {
		return "", fmt.Errorf("inventory: open the password: %w", err)
	}

	return password, nil
}

// credential returns what resolves a server's password at each login.
//
// Parameters:
//   - settings: the server's settings.
//   - row: the stored server.
//
// Returns:
//   - lanplus.Credential: the credential.
//   - error: [ErrPassword] when gpsu cannot reach the password.
//
//nolint:ireturn // The password comes from Vault or from the stored server.
func (s *Service) credential(settings *config.Server, row *store.Server) (lanplus.Credential, error) {
	if settings.PasswordVault != nil {
		if s.cfg.Secrets == nil {
			return nil, refusal.Newf(ErrPassword, "%w", errNoVault)
		}

		return s.cfg.Secrets.Secret(settings.PasswordVault.Ref()), nil
	}

	if s.cfg.Keys == nil {
		return nil, refusal.Newf(ErrPassword, "%w", errNoSealKey)
	}

	return sealedPassword{keys: s.cfg.Keys, server: row.Name, keyID: row.KeyID, sealed: row.SealedPassword}, nil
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
		return "", nil, refusal.Newf(ErrPassword,
			"gpsu has no seal key to encrypt the password with. Name its key in Vault instead")
	case password != "":
		sealed, keyID := s.cfg.Keys.Seal(password, sealPrefix+settings.Name)

		return keyID, sealed, nil
	case existing != nil && existing.SealedPassword != nil:
		return existing.KeyID, existing.SealedPassword, nil
	default:
		return "", nil, refusal.Newf(ErrPassword, "enter a password or name its key in Vault")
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
		return refusal.Newf(ErrPassword, "enter a password or name its key in Vault, not both")
	case s.cfg.Secrets == nil:
		return refusal.Newf(ErrPassword, "%w", errNoVault)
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
