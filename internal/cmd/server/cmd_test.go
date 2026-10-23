// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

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
	"github.com/nicholas-fedor/gpsu/internal/client/server"
	"github.com/nicholas-fedor/gpsu/internal/client/server/mocks"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// errRefused stands in for a change gpsu refuses.
var errRefused = errors.New("refused")

// r730xd is a server as gpsu returns it.
var r730xd = rest.ServerSettings{
	Settings: config.Server{Name: "r730xd", Host: "idrac.example", Username: "gpsu", Template: "quiet"},
	Sealed:   true, Running: true,
}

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

// commandOver returns the server command over a service. It has no stored
// sign-in.
//
// Parameters:
//   - t: the test.
//   - out: where the results go.
//   - servers: manages the servers.
//
// Returns:
//   - *cobra.Command: the command.
func commandOver(t *testing.T, out *bytes.Buffer, servers server.Servers) *cobra.Command {
	t.Helper()

	store := credentials.NewStore(filepath.Join(t.TempDir(), "credentials.json"))
	command := NewCommand(t.Context(), out, servers, env, store)
	command.SilenceErrors, command.SilenceUsage = true, true

	return command
}

// TestServerCommands covers each subcommand. Its arguments and flags reach
// the service. Its result reaches stdout.
func TestServerCommands(t *testing.T) {
	t.Parallel()

	host, template, observe := "idrac.example", "quiet", true
	servers := mocks.NewMockServers(t)
	servers.EXPECT().List(mock.Anything, mock.Anything).Return([]rest.ServerSettings{r730xd}, nil).Once()
	servers.EXPECT().Show(mock.Anything, mock.Anything, "r730xd").Return(r730xd, nil).Once()
	servers.EXPECT().Add(mock.Anything, mock.Anything, "r730xd", &server.Edits{Host: &host, Template: &template}).
		Return(r730xd, nil).Once()
	servers.EXPECT().Edit(mock.Anything, mock.Anything, "r730xd", &server.Edits{Observe: &observe, NewPassword: true}).
		Return(r730xd, nil).Once()
	servers.EXPECT().Test(mock.Anything, mock.Anything, "r730xd").
		Return(rest.ServerCheck{Address: "idrac.example"}, nil).Once()
	servers.EXPECT().Remove(mock.Anything, mock.Anything, "r730xd").Return(nil).Once()

	for _, test := range []struct {
		want string
		args []string
	}{
		{args: []string{"list"}, want: "r730xd  idrac.example"},
		{args: []string{"show", "r730xd"}, want: "host: idrac.example\n"},
		{args: []string{"add", "r730xd", "--host", host, "--template", template}, want: "Added r730xd."},
		{args: []string{"edit", "r730xd", "--observe", "--password"}, want: "Changed r730xd."},
		{args: []string{"test", "r730xd"}, want: "Firmware"},
		{args: []string{"remove", "r730xd"}, want: "Removed r730xd."},
	} {
		var out bytes.Buffer

		command := commandOver(t, &out, servers)
		command.SetArgs(test.args)

		require.NoError(t, command.ExecuteContext(t.Context()), "%+v", test.args)
		assert.Contains(t, out.String(), test.want, "%+v", test.args)
	}
}

// TestServerCommandsFail covers a refusal from gpsu and an invalid flag. An
// invalid flag never reaches the service. The bare command shows its help.
func TestServerCommandsFail(t *testing.T) {
	t.Parallel()

	servers := mocks.NewMockServers(t)
	servers.EXPECT().List(mock.Anything, mock.Anything).Return(nil, errRefused).Once()
	servers.EXPECT().Show(mock.Anything, mock.Anything, "r730xd").Return(rest.ServerSettings{}, errRefused).Once()
	servers.EXPECT().Add(mock.Anything, mock.Anything, "r730xd", mock.Anything).
		Return(rest.ServerSettings{}, errRefused).Once()
	servers.EXPECT().Edit(mock.Anything, mock.Anything, "r730xd", mock.Anything).
		Return(rest.ServerSettings{}, errRefused).Once()
	servers.EXPECT().Test(mock.Anything, mock.Anything, "r730xd").Return(rest.ServerCheck{}, errRefused).Once()
	servers.EXPECT().Remove(mock.Anything, mock.Anything, "r730xd").Return(errRefused).Once()

	for _, args := range [][]string{
		{"list"}, {"show", "r730xd"}, {"add", "r730xd"}, {"edit", "r730xd"}, {"test", "r730xd"}, {"remove", "r730xd"},
	} {
		var out bytes.Buffer

		command := commandOver(t, &out, servers)
		command.SetArgs(args)
		require.ErrorIs(t, command.ExecuteContext(t.Context()), errRefused, "%+v", args)
	}

	for _, args := range [][]string{
		{"add", "r730xd", "--password-vault", "no-key"}, {"edit", "r730xd", "--password-vault", "#key"},
	} {
		var out bytes.Buffer

		command := commandOver(t, &out, servers)
		command.SetArgs(args)
		require.ErrorIs(t, command.ExecuteContext(t.Context()), config.ErrInvalidSetting, "%+v", args)
	}

	var out bytes.Buffer

	command := commandOver(t, &out, servers)
	command.SetOut(&out)
	command.SetArgs(nil)
	require.NoError(t, command.ExecuteContext(t.Context()))
	assert.Contains(t, out.String(), "Manage the servers")
}
