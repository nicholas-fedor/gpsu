// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package provider

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/client/provider"
	"github.com/nicholas-fedor/gpsu/internal/client/provider/mocks"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// errRefused is a refusal from gpsu.
var errRefused = errors.New("refused")

// authentik is the provider as gpsu returns it.
var authentik = rest.ProviderSettings{Name: "Authentik", Issuer: "https://auth.example/", Enabled: true}

// env is the environment the command tests resolve against.
//
// Parameters:
//   - key: the variable name.
//
// Returns:
//   - string: the value.
//   - bool: whether it is set.
func env(key string) (string, bool) {
	value, ok := map[string]string{config.EnvServer: "https://gpsu.example", config.EnvToken: "gpsu_secret"}[key]

	return value, ok
}

// commandOver returns the provider command over a service.
//
// Parameters:
//   - t: the test.
//   - out: where the results go.
//   - providers: manages the provider.
//
// Returns:
//   - *cobra.Command: the command.
func commandOver(t *testing.T, out *bytes.Buffer, providers provider.Providers) *cobra.Command {
	t.Helper()

	store := credentials.NewStore(filepath.Join(t.TempDir(), "credentials.json"))
	command := NewCommand(t.Context(), out, providers, env, store)
	command.SilenceErrors, command.SilenceUsage = true, true

	return command
}

// TestProviderCommands covers each subcommand. Its flags reach the service.
// Its result reaches stdout.
func TestProviderCommands(t *testing.T) {
	t.Parallel()

	issuer := "https://auth.example/"
	providers := mocks.NewMockProviders(t)
	providers.EXPECT().Show(mock.Anything, mock.Anything).Return(authentik, nil).Once()
	providers.EXPECT().Set(mock.Anything, mock.Anything, &provider.Edits{
		Issuer: &issuer, NewSecret: true, ConfirmIssuer: true,
	}).Return(authentik, nil).Once()
	providers.EXPECT().Remove(mock.Anything, mock.Anything).Return(nil).Once()

	for _, test := range []struct {
		want string
		args []string
	}{
		{args: []string{"show"}, want: "Authentik"},
		{args: []string{"set", "--issuer", issuer, "--client-secret", "--yes"}, want: "Identity provider saved."},
		{args: []string{"remove", "--yes"}, want: "Identity provider removed."},
	} {
		var out bytes.Buffer

		command := commandOver(t, &out, providers)
		command.SetArgs(test.args)

		require.NoError(t, command.ExecuteContext(t.Context()), "%+v", test.args)
		assert.Contains(t, out.String(), test.want, "%+v", test.args)
	}
}

// TestProviderCommandsFail covers a refusal from gpsu and a removal without
// --yes. An invalid flag never reaches the service. The bare command shows
// its help.
func TestProviderCommandsFail(t *testing.T) {
	t.Parallel()

	providers := mocks.NewMockProviders(t)
	providers.EXPECT().Show(mock.Anything, mock.Anything).Return(rest.ProviderSettings{}, errRefused).Once()

	var out bytes.Buffer

	for _, test := range []struct {
		want error
		args []string
	}{
		{args: []string{"show"}, want: errRefused},
		{args: []string{"remove"}, want: errNotConfirmed},
		{args: []string{"set", "--cli-client", "no-hash"}, want: config.ErrInvalidSetting},
	} {
		command := commandOver(t, &out, providers)
		command.SetArgs(test.args)

		require.ErrorIs(t, command.ExecuteContext(t.Context()), test.want, "%+v", test.args)
	}

	command := commandOver(t, &out, providers)
	command.SetOut(&out)
	command.SetArgs(nil)
	require.NoError(t, command.ExecuteContext(t.Context()))
	assert.Contains(t, out.String(), "Manage the OpenID Connect provider")
}
