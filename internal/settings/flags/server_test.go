// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"testing"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	serverClient "github.com/nicholas-fedor/gpsu/internal/client/server"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// resolveServerFlags binds the server flags to a fresh flag set and parses
// args.
//
// Parameters:
//   - t: the test.
//   - args: the command-line flags.
//
// Returns:
//   - serverClient.Edits: the edits.
//   - error: the resolution error.
func resolveServerFlags(t *testing.T, args []string) (serverClient.Edits, error) {
	t.Helper()

	set := pflag.NewFlagSet("server", pflag.ContinueOnError)
	serverFlags := &Server{}
	serverFlags.Bind(set)
	serverFlags.BindPassword(set)
	require.NoError(t, set.Parse(args))

	return serverFlags.Resolve()
}

// TestServerResolve covers the edits the flags make. A flag left out edits
// nothing. A flag passed edits its setting even to its zero value.
func TestServerResolve(t *testing.T) {
	t.Parallel()

	edits, err := resolveServerFlags(t, nil)
	require.NoError(t, err)
	assert.Equal(t, serverClient.Edits{}, edits)

	edits, err = resolveServerFlags(t, []string{
		"--file", "r730xd.yaml", "--host", "192.0.2.10", "--username", "gpsu", "--template", "quiet",
		"--privilege", "user", "--hysteresis", "0", "--observe=false", "--password-vault", "gpsu/r730xd#password",
		"--password",
	})
	require.NoError(t, err)

	host, username, template, privilege, hysteresis, observe := "192.0.2.10", "gpsu", "quiet", "user", 0.0, false
	assert.Equal(t, serverClient.Edits{
		Host: &host, Username: &username, Template: &template, Privilege: &privilege, Hysteresis: &hysteresis,
		Observe: &observe, PasswordVault: &config.VaultSecret{Mount: "", Path: "gpsu/r730xd", Key: "password"},
		File: "r730xd.yaml", NewPassword: true,
	}, edits)
}

// TestServerResolveVault covers a --password-vault value without a path or a
// key. It is an invalid setting. An unbound flag set edits nothing.
func TestServerResolveVault(t *testing.T) {
	t.Parallel()

	for _, value := range []string{"gpsu/r730xd", "#password", "gpsu/r730xd#"} {
		_, err := resolveServerFlags(t, []string{"--password-vault", value})
		require.ErrorIs(t, err, config.ErrInvalidSetting, value)
	}

	edits, err := (&Server{}).Resolve()
	require.NoError(t, err)
	assert.Equal(t, serverClient.Edits{}, edits)
}
