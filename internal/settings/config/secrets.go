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

// SecretRef names where a secret comes from. Exactly one source is set.
type SecretRef struct {
	// Vault names a key of a KV version 2 secret in Vault or OpenBao. It
	// needs the vault block.
	Vault *VaultSecret `json:"vault,omitempty" yaml:"vault,omitempty"`

	// File is a file holding the secret, such as a mounted Docker or
	// Kubernetes secret.
	File string `json:"file,omitempty" yaml:"file,omitempty"`
}

// VaultSecret names one key of a KV version 2 secret.
type VaultSecret struct {
	// Mount is where the KV engine is mounted. It defaults to "secret".
	Mount string `json:"mount,omitempty" yaml:"mount,omitempty"`

	// Path is the secret's path within the mount.
	Path string `json:"path" yaml:"path"`

	// Key is the key within the secret.
	Key string `json:"key" yaml:"key"`
}

// resolvedSecret is a secret read from its file, or the key in Vault that
// gpsu reads when it starts.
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
	errSecretSources = errors.New("set exactly one of file and vault")

	// errNoVault reports a reference to Vault without the vault block.
	errNoVault = errors.New("vault needs the vault block")
)

// read resolves a reference. A file is read now, without surrounding space.
// A key in Vault is left for gpsu to read when it starts.
//
// Parameters:
//   - key: the setting's name, for errors.
//   - readFile: reads the file.
//   - secrets: the vault block, or nil when there is none.
//
// Returns:
//   - resolvedSecret: the value, or the key in Vault.
//   - error: [ErrInvalidSetting] for a reference [SecretRef.source] refuses,
//     or a file that cannot be read or is empty.
func (r SecretRef) read(key string, readFile ReadFile, secrets *vault.Config) (resolvedSecret, error) {
	resolved, err := r.source(key, secrets)
	if err != nil || resolved.ref != nil {
		return resolved, err
	}

	contents, err := readFile(resolved.file)
	if err != nil {
		return resolvedSecret{}, fmt.Errorf("%w: %s: %w", ErrInvalidSetting, key, err)
	}

	resolved.value = secret.Secret(strings.TrimSpace(string(contents)))
	if resolved.value == "" {
		return resolvedSecret{}, fmt.Errorf("%w: %s: %w: %s", ErrInvalidSetting, key, errEmptyFile, resolved.file)
	}

	return resolved, nil
}

// source checks a reference and names its source, without reading it.
//
// Parameters:
//   - key: the setting's name, for errors.
//   - secrets: the vault block, or nil when there is none.
//
// Returns:
//   - resolvedSecret: the file or the key in Vault.
//   - error: [ErrInvalidSetting] for both or neither source, a reference to
//     Vault without the vault block, or an unsafe path.
func (r SecretRef) source(key string, secrets *vault.Config) (resolvedSecret, error) {
	switch {
	case (r.File == "") == (r.Vault == nil):
		return resolvedSecret{}, fmt.Errorf("%w: %s: %w", ErrInvalidSetting, key, errSecretSources)
	case r.Vault == nil:
		return resolvedSecret{ref: nil, file: r.File, value: ""}, nil
	case secrets == nil:
		return resolvedSecret{}, fmt.Errorf("%w: %s: %w", ErrInvalidSetting, key, errNoVault)
	default:
	}

	ref := vault.Ref{Mount: r.Vault.Mount, Path: r.Vault.Path, Key: r.Vault.Key}
	if ref.Mount == "" {
		ref.Mount = defaultKVMount
	}

	err := ref.Validate()
	if err != nil {
		return resolvedSecret{}, fmt.Errorf("%w: %s.vault: %w", ErrInvalidSetting, key, err)
	}

	return resolvedSecret{ref: &ref, file: "", value: ""}, nil
}
