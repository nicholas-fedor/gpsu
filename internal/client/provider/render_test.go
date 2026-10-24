// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package provider

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/provider"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// TestWriteProvider covers the provider's output. Without one, it says how
// to set one and names the redirect URL. With one, it lists its settings
// and command-line clients. A role without groups reads none.
func TestWriteProvider(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	require.NoError(t, WriteProvider(&out, &rest.ProviderSettings{RedirectURL: "https://gpsu.example/auth/callback"}))
	assert.Contains(t, out.String(), "No identity provider is set.")
	assert.Contains(t, out.String(), "https://gpsu.example/auth/callback")

	out.Reset()
	require.NoError(t, WriteSaved(&out, &rest.ProviderSettings{
		Name: "", Issuer: "https://auth.example/", ClientID: "gpsu-web", Enabled: true,
		ClientSecretVault: &config.VaultSecret{Mount: "kv", Path: "gpsu/oidc", Key: "secret"},
		CLI:               []provider.Client{{Issuer: "https://auth.example/cli/", ClientID: "gpsu-cli"}},
		Roles:             provider.Roles{Admins: []string{"a", "b"}},
	}))

	text := out.String()
	assert.Contains(t, text, "Identity provider saved.")
	assert.Contains(t, text, "(generic)")
	assert.Contains(t, text, "in Vault at kv:gpsu/oidc#secret")
	assert.Contains(t, text, "Admins         a, b")
	assert.Contains(t, text, "Viewers        none")
	assert.Contains(t, text, "https://auth.example/cli/  gpsu-cli")

	out.Reset()
	require.NoError(t, WriteProvider(&out, &rest.ProviderSettings{Name: "Authentik", Enabled: true}))
	assert.Contains(t, out.String(), "encrypted with the seal key")

	out.Reset()
	require.NoError(t, WriteRemoved(&out))
	assert.Equal(t, "Identity provider removed. Its users are signed out.\n", out.String())
}
