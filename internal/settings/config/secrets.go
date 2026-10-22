// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

// SecretRef names where a secret comes from.
type SecretRef struct {
	// File is a file holding the secret, such as a mounted Docker or
	// Kubernetes secret.
	File string `json:"file,omitempty" yaml:"file,omitempty"`
}

// fileOf returns the file a reference names, or "" for none.
//
// Parameters:
//   - ref: the reference, or nil.
//
// Returns:
//   - string: the file.
func fileOf(ref *SecretRef) string {
	if ref == nil {
		return ""
	}

	return ref.File
}
