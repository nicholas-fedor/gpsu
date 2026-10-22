// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// TestSecretRefSource covers each kind of reference. A file names its file.
// A key in Vault gets the default mount when none is set. Both sources,
// neither, and Vault without the vault block are refused.
func TestSecretRefSource(t *testing.T) {
	t.Parallel()

	secrets := &vault.Config{}

	resolved, err := SecretRef{Vault: nil, File: "/run/secrets/p"}.source("password", nil)
	require.NoError(t, err)
	assert.Equal(t, "/run/secrets/p", resolved.file)
	assert.Nil(t, resolved.ref)

	inVault := SecretRef{Vault: &VaultSecret{Mount: "", Path: "gpsu/a", Key: "p"}, File: ""}

	resolved, err = inVault.source("password", secrets)
	require.NoError(t, err)
	assert.Empty(t, resolved.file)
	assert.Equal(t, &vault.Ref{Mount: "secret", Path: "gpsu/a", Key: "p"}, resolved.ref)

	for name, test := range map[string]struct {
		secrets *vault.Config
		ref     SecretRef
	}{
		"both":     {ref: SecretRef{Vault: &VaultSecret{Mount: "", Path: "a", Key: "p"}, File: "f"}, secrets: secrets},
		"neither":  {ref: SecretRef{Vault: nil, File: ""}, secrets: secrets},
		"no block": {ref: SecretRef{Vault: &VaultSecret{Mount: "", Path: "a", Key: "p"}, File: ""}, secrets: nil},
	} {
		_, err = test.ref.source("password", test.secrets)
		require.ErrorIs(t, err, ErrInvalidSetting, name)
	}
}

// TestSecretRefRead covers reading a reference. A file's value loses its
// surrounding space. An empty or missing file is refused. A key in Vault is
// left unread.
func TestSecretRefRead(t *testing.T) {
	t.Parallel()

	read := filesOf(map[string]string{"secret": "  s3cret\n", "empty": "\n"})

	resolved, err := SecretRef{Vault: nil, File: "secret"}.read("api.oidc.clientSecret", read, nil)
	require.NoError(t, err)
	assert.Equal(t, secret.Secret("s3cret"), resolved.value)

	for _, file := range []string{"empty", "missing"} {
		_, err = SecretRef{Vault: nil, File: file}.read("api.oidc.clientSecret", read, nil)
		require.ErrorIs(t, err, ErrInvalidSetting, file)
	}

	resolved, err = SecretRef{Vault: &VaultSecret{Mount: "kv", Path: "a", Key: "k"}, File: ""}.read(
		"api.oidc.clientSecret", read, &vault.Config{},
	)
	require.NoError(t, err)
	assert.Empty(t, resolved.value)
	assert.NotNil(t, resolved.ref)
}
