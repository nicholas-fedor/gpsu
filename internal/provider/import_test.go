// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package provider

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// fileAPI returns an api block with a provider like the configuration file
// gives.
//
// Returns:
//   - *config.API: the block.
func fileAPI() *config.API {
	return &config.API{
		ProviderName: "Authentik",
		Auth: &auth.Config{
			Web:   auth.Client{Issuer: "https://auth.example/o/gpsu/", ID: "gpsu-web", Secret: clientSecret},
			CLI:   []auth.Client{{Issuer: "https://auth.example/o/gpsu-cli/", ID: "gpsu-cli", Secret: ""}},
			Roles: auth.Roles{Admins: []string{"gpsu-admins"}, Operators: nil, Viewers: nil},
		},
	}
}

// TestImport covers importing the file's provider. It runs once. Sign-in
// then uses it. A second import leaves a later change alone.
func TestImport(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	imported, err := fix.service.Import(t.Context(), fileAPI())
	require.NoError(t, err)
	assert.True(t, imported)

	require.NoError(t, fix.service.Start(t.Context()))
	assert.Equal(t, "https://auth.example/o/gpsu/", fix.live.Issuer())
	assert.Equal(t, "Authentik", fix.live.Name())

	current, err := fix.service.Current(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []Client{{Issuer: "https://auth.example/o/gpsu-cli/", ClientID: "gpsu-cli"}}, current.CLI)
	assert.Equal(t, []string{"gpsu-admins"}, current.Roles.Admins)

	require.NoError(t, fix.service.Remove(t.Context(), "local:nick"))

	imported, err = fix.service.Import(t.Context(), fileAPI())
	require.NoError(t, err)
	assert.False(t, imported, "a removed provider does not come back")
}

// TestImportNone covers a file without a provider. The import is recorded.
// A provider added to the file later is ignored.
func TestImportNone(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	imported, err := fix.service.Import(t.Context(), nil)
	require.NoError(t, err)
	assert.False(t, imported)

	imported, err = fix.service.Import(t.Context(), fileAPI())
	require.NoError(t, err)
	assert.False(t, imported)
}

// TestImportKeepsSet covers a store that has a provider already. The file's
// provider does not replace it.
func TestImportKeepsSet(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	require.NoError(t, fix.service.Save(t.Context(), "local:nick", changeOf("https://mine.example/")))

	imported, err := fix.service.Import(t.Context(), fileAPI())
	require.NoError(t, err)
	assert.False(t, imported)
	assert.Equal(t, "https://mine.example/", fix.live.Issuer())
}

// TestImportSecrets covers where an imported secret goes. One from Vault
// stays named in Vault. One from a file needs a seal key. Without one, the
// import fails and runs again at the next start.
func TestImportSecrets(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	_, err := fix.with(nil).Import(t.Context(), fileAPI())
	require.ErrorIs(t, err, ErrInvalid)
	assert.Contains(t, err.Error(), "api.oidc")

	_, err = fix.store.Setting(t.Context(), importedSetting)
	require.ErrorIs(t, err, store.ErrNotFound)

	withVault := New(Config{
		Store: fix.store, Live: fix.live, Secrets: noVault{}, Log: discard{}, Keys: nil, Now: nil,
		Check: fix.checks.check, PublicURL: "https://gpsu.example",
	})

	api := fileAPI()
	api.ClientSecretRef = &vault.Ref{Mount: "kv", Path: "gpsu/oidc", Key: "secret"}

	imported, err := withVault.Import(t.Context(), api)
	require.NoError(t, err)
	assert.True(t, imported)

	current, err := withVault.Current(t.Context())
	require.NoError(t, err)
	assert.Equal(t, &config.VaultSecret{Mount: "kv", Path: "gpsu/oidc", Key: "secret"}, current.SecretVault)
}
