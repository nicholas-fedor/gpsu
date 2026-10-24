// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"testing"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	providerClient "github.com/nicholas-fedor/gpsu/internal/client/provider"
	"github.com/nicholas-fedor/gpsu/internal/provider"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// resolveProviderFlags binds the provider flags to a fresh flag set and
// parses args.
//
// Parameters:
//   - t: the test.
//   - args: the command-line flags.
//
// Returns:
//   - providerClient.Edits: the edits.
//   - error: the resolution error.
func resolveProviderFlags(t *testing.T, args []string) (providerClient.Edits, error) {
	t.Helper()

	set := pflag.NewFlagSet("provider", pflag.ContinueOnError)
	providerFlags := &Provider{}
	providerFlags.Bind(set)
	require.NoError(t, set.Parse(args))

	return providerFlags.Resolve()
}

// TestProviderFlags covers the provider's flags. Only flags given become
// edits. none clears a list. A command-line client is ISSUER#CLIENT_ID.
func TestProviderFlags(t *testing.T) {
	t.Parallel()

	edits, err := resolveProviderFlags(t, nil)
	require.NoError(t, err)
	assert.Equal(t, providerClient.Edits{}, edits)

	edits, err = resolveProviderFlags(t, []string{
		"--name", "Authentik", "--issuer", "https://auth.example/", "--client-id", "web", "--admins", "a,b",
		"--viewers", "none", "--cli-client", "https://auth.example/cli/#cli", "--client-secret-vault",
		"kv:gpsu/oidc#secret", "--yes",
	})
	require.NoError(t, err)
	assert.Equal(t, "Authentik", *edits.Name)
	assert.Equal(t, "https://auth.example/", *edits.Issuer)
	assert.Equal(t, "web", *edits.ClientID)
	assert.Equal(t, []string{"a", "b"}, *edits.Admins)
	assert.Empty(t, *edits.Viewers)
	assert.Nil(t, edits.Operators)
	assert.Equal(t, []provider.Client{{Issuer: "https://auth.example/cli/", ClientID: "cli"}}, *edits.CLI)
	assert.Equal(t, &config.VaultSecret{Mount: "kv", Path: "gpsu/oidc", Key: "secret"}, edits.SecretVault)
	assert.True(t, edits.ConfirmIssuer)

	edits, err = resolveProviderFlags(t, []string{"--cli-client", "none"})
	require.NoError(t, err)
	assert.Empty(t, *edits.CLI)

	for _, args := range [][]string{
		{"--cli-client", "https://auth.example/"},
		{"--client-secret-vault", "no-key"},
	} {
		_, err = resolveProviderFlags(t, args)
		require.ErrorIs(t, err, config.ErrInvalidSetting, "%v", args)
	}
}
