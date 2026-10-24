// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"fmt"
	"strings"

	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// VaultSecret names one key of a KV version 2 secret.
type VaultSecret struct {
	// Mount is where the KV engine is mounted. It defaults to "secret".
	Mount string `json:"mount,omitempty" yaml:"mount,omitempty"`

	// Path is the secret's path within the mount.
	Path string `json:"path" yaml:"path"`

	// Key is the key within the secret.
	Key string `json:"key" yaml:"key"`
}

// secretRef names where a secret comes from. That is a file or a key in Vault.
// Exactly one is set.
type secretRef struct {
	// vault names a key of a KV version 2 secret in Vault or OpenBao. It
	// needs the vault block.
	vault *VaultSecret

	// file is a file holding the secret. One example is a mounted Docker or
	// Kubernetes secret.
	file string

	// fileSetting names the setting that holds file. Errors name it.
	fileSetting string

	// vaultSetting names the setting that holds vault. Errors name it.
	vaultSetting string
}

// resolvedSecret is a resolved secret. It holds the value read from its file
// or the key in Vault that gpsu reads when it starts.
type resolvedSecret struct {
	// ref is the key in Vault, or nil when the value came from a file.
	ref *vault.Ref

	// file is the file the secret came from, or "" for Vault.
	file string

	// value is the secret read from its file, or "" for Vault.
	value secret.Secret
}

// defaultKVMount is where Vault mounts its KV engine by default.
const defaultKVMount = "secret"

// Secret reference errors.
var (
	// errSecretSources reports a reference with both or neither source.
	errSecretSources = errors.New("set exactly one")

	// errNoVault reports a reference to Vault without the vault block.
	errNoVault = errors.New("needs the vault block")
)

// Ref returns the key in Vault. The mount defaults to "secret".
//
// Returns:
//   - vault.Ref: the key.
func (v *VaultSecret) Ref() vault.Ref {
	ref := vault.Ref{Mount: v.Mount, Path: v.Path, Key: v.Key}
	if ref.Mount == "" {
		ref.Mount = defaultKVMount
	}

	return ref
}

// ParseVaultSecret reads a key in Vault from its text. The text is
// [MOUNT:]PATH#KEY. Without a mount, the mount is the default.
//
// Parameters:
//   - text: the key's text such as "kv:gpsu/r730xd#password".
//
// Returns:
//   - *VaultSecret: the key.
//   - error: [ErrInvalidSetting] for text without a path or a key.
func ParseVaultSecret(text string) (*VaultSecret, error) {
	path, key, ok := strings.Cut(strings.TrimSpace(text), "#")

	mount, inMount, named := strings.Cut(path, ":")
	if !named {
		mount, inMount = "", path
	}

	if !ok || inMount == "" || key == "" {
		return nil, fmt.Errorf("%w: %q is not [MOUNT:]PATH#KEY", ErrInvalidSetting, text)
	}

	return &VaultSecret{Mount: mount, Path: inMount, Key: key}, nil
}

// String writes the key as [ParseVaultSecret] reads it. The default mount is
// left out.
//
// Returns:
//   - string: the key's text.
func (v *VaultSecret) String() string {
	text := v.Path + "#" + v.Key
	if v.Mount != "" && v.Mount != defaultKVMount {
		text = v.Mount + ":" + text
	}

	return text
}

// newSecretRef names a secret set by a pair of settings such as passwordFile
// and passwordVault.
//
// Parameters:
//   - setting: the settings' name without the File or Vault suffix.
//   - file: the file, or "".
//   - inVault: the key in Vault, or nil.
//
// Returns:
//   - secretRef: the reference.
func newSecretRef(setting, file string, inVault *VaultSecret) secretRef {
	return secretRef{vault: inVault, file: file, fileSetting: setting + "File", vaultSetting: setting + "Vault"}
}

// both reports whether the setting names both sources.
//
// Returns:
//   - bool: true when the file and the key in Vault are both set.
func (r secretRef) both() bool {
	return r.file != "" && r.vault != nil
}

// read resolves a reference. A file is read now and trimmed of surrounding
// space. A key in Vault is left for gpsu to read when it starts.
//
// Parameters:
//   - readFile: reads the file.
//   - secrets: the vault block, or nil when there is none.
//
// Returns:
//   - resolvedSecret: the value or the key in Vault.
//   - error: [ErrInvalidSetting] for a reference [secretRef.source] refuses or
//     for a file that cannot be read or is empty.
func (r secretRef) read(readFile ReadFile, secrets *vault.Config) (resolvedSecret, error) {
	resolved, err := r.source(secrets)
	if err != nil || resolved.ref != nil {
		return resolved, err
	}

	contents, err := readFile(resolved.file)
	if err != nil {
		return resolvedSecret{}, fmt.Errorf("%w: %s: %w", ErrInvalidSetting, r.fileSetting, err)
	}

	resolved.value = secret.Secret(strings.TrimSpace(string(contents)))
	if resolved.value == "" {
		return resolvedSecret{}, fmt.Errorf(
			"%w: %s: %w: %s", ErrInvalidSetting, r.fileSetting, errEmptyFile, resolved.file,
		)
	}

	return resolved, nil
}

// set reports whether the setting names a source.
//
// Returns:
//   - bool: true when the file or the key in Vault is set.
func (r secretRef) set() bool {
	return r.file != "" || r.vault != nil
}

// setting names the setting that is set. It is the file's when a file is set.
// Otherwise it is Vault's.
//
// Returns:
//   - string: the setting's name.
func (r secretRef) setting() string {
	if r.file != "" {
		return r.fileSetting
	}

	return r.vaultSetting
}

// source checks a reference and names its source. It does not read the secret.
//
// Parameters:
//   - secrets: the vault block, or nil when there is none.
//
// Returns:
//   - resolvedSecret: the file or the key in Vault.
//   - error: [ErrInvalidSetting] for both or neither source, a reference to
//     Vault without the vault block, or an unsafe path.
func (r secretRef) source(secrets *vault.Config) (resolvedSecret, error) {
	switch {
	case r.set() == r.both():
		return resolvedSecret{}, fmt.Errorf(
			"%w: %s or %s: %w", ErrInvalidSetting, r.fileSetting, r.vaultSetting, errSecretSources,
		)
	case r.vault == nil:
		return resolvedSecret{ref: nil, file: r.file, value: ""}, nil
	case secrets == nil:
		return resolvedSecret{}, fmt.Errorf("%w: %s: %w", ErrInvalidSetting, r.vaultSetting, errNoVault)
	default:
	}

	ref := r.vault.Ref()

	err := ref.Validate()
	if err != nil {
		return resolvedSecret{}, fmt.Errorf("%w: %s: %w", ErrInvalidSetting, r.vaultSetting, err)
	}

	return resolvedSecret{ref: &ref, file: "", value: ""}, nil
}
