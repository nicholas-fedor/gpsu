// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// SealSettings name the key that seals the secrets gpsu keeps in its
// database. Server passwords and notification targets set at runtime are
// such secrets. A copy of the database then holds no usable credential.
type SealSettings struct {
	// KeyVault names the key's key in Vault. It takes the place of KeyFile.
	KeyVault *VaultSecret `json:"keyVault,omitempty" yaml:"keyVault,omitempty"`

	// KeyFile is a file holding the key. It needs at least 32 random
	// characters.
	KeyFile string `json:"keyFile,omitempty" yaml:"keyFile,omitempty"`

	// PreviousKeyFiles are files holding keys that sealed older secrets.
	// gpsu seals each such secret again under the current key when it
	// starts.
	PreviousKeyFiles []string `json:"previousKeyFiles,omitempty" yaml:"previousKeyFiles,omitempty"`

	// PreviousKeyVault names previous keys in Vault. It adds to
	// PreviousKeyFiles.
	PreviousKeyVault []VaultSecret `json:"previousKeyVault,omitempty" yaml:"previousKeyVault,omitempty"`
}

// Secret is a secret read from a file, or a reference to one in Vault that
// gpsu reads when it starts.
type Secret struct {
	// Ref is the secret's key in Vault, or nil for a secret read from a file.
	Ref *vault.Ref

	// Value is the secret. It is empty until a secret from Vault is read.
	Value secret.Secret
}

// errNoKey reports previous keys without a current key.
var errNoKey = errors.New("previous keys need a key")

// Resolve reads the keys. The current key comes first.
//
// Parameters:
//   - readFile: reads the key files.
//   - secrets: reaches Vault, or nil without a vault block.
//
// Returns:
//   - []Secret: the keys, or nil without a seal block or a key.
//   - error: [ErrInvalidSetting] for a key that is missing or too short.
func (s *SealSettings) Resolve(readFile ReadFile, secrets *vault.Config) ([]Secret, error) {
	if s == nil {
		return nil, nil
	}

	refs := s.keyRefs()
	if !refs[0].set() {
		if len(refs) > 1 {
			return nil, fmt.Errorf("%w: %s: %w", ErrInvalidSetting, refs[1].setting(), errNoKey)
		}

		return nil, nil
	}

	keys := make([]Secret, 0, len(refs))

	for _, ref := range refs {
		key, err := ref.read(readFile, secrets)
		if err != nil {
			return nil, err
		}

		if key.ref == nil {
			_, err = seal.NewKey(key.value)
			if err != nil {
				return nil, fmt.Errorf("%w: %s: %w", ErrInvalidSetting, ref.setting(), err)
			}
		}

		keys = append(keys, Secret{Ref: key.ref, Value: key.value})
	}

	return keys, nil
}

// keyRefs lists the keys' settings with the current key first.
//
// Returns:
//   - []secretRef: the settings.
func (s *SealSettings) keyRefs() []secretRef {
	refs := make([]secretRef, 0, 1+len(s.PreviousKeyFiles)+len(s.PreviousKeyVault))

	refs = append(refs, newSecretRef("seal.key", s.KeyFile, s.KeyVault))

	for i, file := range s.PreviousKeyFiles {
		setting := fmt.Sprintf("seal.previousKeyFiles[%d]", i)

		refs = append(refs, secretRef{vault: nil, file: file, fileSetting: setting, vaultSetting: setting})
	}

	for i := range s.PreviousKeyVault {
		setting := fmt.Sprintf("seal.previousKeyVault[%d]", i)

		refs = append(refs, secretRef{
			vault: &s.PreviousKeyVault[i], file: "", fileSetting: setting, vaultSetting: setting,
		})
	}

	return refs
}
