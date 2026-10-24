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

	resolved, err := newSecretRef("password", "/run/secrets/p", nil).source(nil)
	require.NoError(t, err)
	assert.Equal(t, "/run/secrets/p", resolved.file)
	assert.Nil(t, resolved.ref)

	inVault := newSecretRef("password", "", &VaultSecret{Mount: "", Path: "gpsu/a", Key: "p"})

	resolved, err = inVault.source(secrets)
	require.NoError(t, err)
	assert.Empty(t, resolved.file)
	assert.Equal(t, &vault.Ref{Mount: "secret", Path: "gpsu/a", Key: "p"}, resolved.ref)

	for name, test := range map[string]struct {
		secrets *vault.Config
		want    string
		ref     secretRef
	}{
		"both": {
			ref:     newSecretRef("password", "f", &VaultSecret{Mount: "", Path: "a", Key: "p"}),
			secrets: secrets, want: "passwordFile or passwordVault",
		},
		"neither": {ref: newSecretRef("password", "", nil), secrets: secrets, want: "passwordFile or passwordVault"},
		"no block": {
			ref:     newSecretRef("password", "", &VaultSecret{Mount: "", Path: "a", Key: "p"}),
			secrets: nil, want: "passwordVault",
		},
	} {
		_, err = test.ref.source(test.secrets)
		require.ErrorIs(t, err, ErrInvalidSetting, name)
		assert.ErrorContains(t, err, test.want, name)
	}
}

// TestSecretRefRead covers reading a reference. A file's value loses its
// surrounding space. An empty or missing file is refused. A key in Vault is
// left unread.
func TestSecretRefRead(t *testing.T) {
	t.Parallel()

	read := filesOf(map[string]string{"secret": "  s3cret\n", "empty": "\n"})

	resolved, err := newSecretRef("api.oidc.clientSecret", "secret", nil).read(read, nil)
	require.NoError(t, err)
	assert.Equal(t, secret.Secret("s3cret"), resolved.value)

	for _, file := range []string{"empty", "missing"} {
		_, err = newSecretRef("api.oidc.clientSecret", file, nil).read(read, nil)
		require.ErrorIs(t, err, ErrInvalidSetting, file)
		require.ErrorContains(t, err, "api.oidc.clientSecretFile", file)
	}

	resolved, err = newSecretRef("api.oidc.clientSecret", "", &VaultSecret{Mount: "kv", Path: "a", Key: "k"}).read(
		read, &vault.Config{},
	)
	require.NoError(t, err)
	assert.Empty(t, resolved.value)
	assert.NotNil(t, resolved.ref)
}

// TestParseVaultSecret covers a key with and without a mount. Each one
// writes back as it was read. The default mount is left out. Text without a
// path or a key is an invalid setting.
func TestParseVaultSecret(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]VaultSecret{
		"gpsu/r730xd#password":    {Mount: "", Path: "gpsu/r730xd", Key: "password"},
		"kv:gpsu/r730xd#password": {Mount: "kv", Path: "gpsu/r730xd", Key: "password"},
	} {
		key, err := ParseVaultSecret(text)
		require.NoError(t, err, text)
		assert.Equal(t, &want, key, text)
		assert.Equal(t, text, key.String())
	}

	assert.Equal(t, "p#k", (&VaultSecret{Mount: "secret", Path: "p", Key: "k"}).String())

	for _, text := range []string{"", "gpsu/r730xd", "#password", "gpsu/r730xd#", "kv:#password"} {
		_, err := ParseVaultSecret(text)
		require.ErrorIs(t, err, ErrInvalidSetting, text)
	}
}
