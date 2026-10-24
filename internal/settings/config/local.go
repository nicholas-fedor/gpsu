// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"fmt"
	"slices"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// LocalSettings configure sign-in to local accounts with a password. They need
// no identity provider.
type LocalSettings struct {
	// Users are the accounts set in the configuration file. gpsu imports
	// them into its database once.
	Users []LocalUserSettings `json:"users,omitempty" yaml:"users,omitempty"`
}

// LocalUserSettings are one local account in the configuration file.
type LocalUserSettings struct {
	// PasswordHashVault names the password hash's key in Vault. It takes the
	// place of PasswordHashFile.
	PasswordHashVault *VaultSecret `json:"passwordHashVault,omitempty" yaml:"passwordHashVault,omitempty"`

	// Username names the account. It holds lowercase letters, digits, dots,
	// dashes, and underscores.
	Username string `json:"username" yaml:"username"`

	// Role is the role the account starts with: viewer, operator, or admin.
	Role string `json:"role" yaml:"role"`

	// PasswordHashFile is a file holding the account's Argon2id password hash.
	// gpsu password hash writes it.
	PasswordHashFile string `json:"passwordHashFile,omitempty" yaml:"passwordHashFile,omitempty"`
}

// Local is the resolved configuration of local accounts.
type Local struct {
	// Users are the accounts set in the configuration file.
	Users []LocalUser
}

// LocalUser is one resolved local account.
type LocalUser struct {
	// HashRef is the password hash's key in Vault. gpsu reads it when it
	// starts. It is nil when the hash came from a file.
	HashRef *vault.Ref

	// Username names the account.
	Username string

	// Role is the role the account starts with.
	Role auth.Role

	// Hash is the password hash, or "" when gpsu reads it from Vault.
	Hash secret.Secret
}

// errDuplicateUsername reports two local accounts with the same username.
var errDuplicateUsername = errors.New("username is used twice")

// resolve checks the accounts and reads their hashes from their files.
//
// Parameters:
//   - readFile: reads the hash files.
//   - secrets: the vault block, or nil when there is none.
//
// Returns:
//   - *Local: the accounts.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s *LocalSettings) resolve(readFile ReadFile, secrets *vault.Config) (*Local, error) {
	local := &Local{Users: make([]LocalUser, 0, len(s.Users))}

	for i, user := range s.Users {
		key := fmt.Sprintf("api.local.users[%d]", i)

		err := accounts.CheckUsername(user.Username)
		if err != nil {
			return nil, fmt.Errorf("%w: %s.username: %w", ErrInvalidSetting, key, err)
		}

		taken := func(other LocalUser) bool { return other.Username == user.Username }
		if slices.ContainsFunc(local.Users, taken) {
			return nil, fmt.Errorf("%w: %s.username: %w: %q",
				ErrInvalidSetting, key, errDuplicateUsername, user.Username)
		}

		role := auth.Role(user.Role)
		if !role.Valid() {
			return nil, fmt.Errorf("%w: %s.role: %w %q, want viewer, operator, or admin",
				ErrInvalidSetting, key, errUnknownValue, user.Role)
		}

		hash, err := newSecretRef(key+".passwordHash", user.PasswordHashFile, user.PasswordHashVault).read(
			readFile, secrets,
		)
		if err != nil {
			return nil, err
		}

		if hash.ref == nil {
			_, err = password.Parse(hash.value.Reveal())
			if err != nil {
				return nil, fmt.Errorf("%w: %s.passwordHashFile: %w", ErrInvalidSetting, key, err)
			}
		}

		local.Users = append(local.Users, LocalUser{
			HashRef: hash.ref, Username: user.Username, Role: role, Hash: hash.value,
		})
	}

	return local, nil
}
