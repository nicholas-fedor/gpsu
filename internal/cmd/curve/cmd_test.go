// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package curve

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/client/curve/mocks"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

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

// commandOver returns the curve command over a fake. It has no stored
// sign-in.
//
// Parameters:
//   - t: the test.
//   - out: where the results go.
//   - curves: reads and changes the curves.
//
// Returns:
//   - *cobra.Command: the command.
func commandOver(t *testing.T, out *bytes.Buffer, curves *mocks.MockCurves) *cobra.Command {
	t.Helper()

	store := credentials.NewStore(filepath.Join(t.TempDir(), "credentials.json"))
	command := NewCommand(t.Context(), out, curves, env, store)
	command.SilenceErrors, command.SilenceUsage = true, true

	return command
}

// TestCurveCommand covers each subcommand reaching the curves with the
// resolved settings. Each subcommand writes what it did. The command alone
// writes its help.
func TestCurveCommand(t *testing.T) {
	t.Parallel()

	quiet := curve.Curve{{Temp: 45, Percent: 10}}
	view := rest.CurveView{State: rest.CurveState{RevisionID: 2}, Active: quiet, Configured: quiet}
	server := mock.MatchedBy(func(cfg client.Config) bool { return cfg.Server.String() == "https://gpsu.example" })

	curves := mocks.NewMockCurves(t)
	curves.EXPECT().Show(mock.Anything, server, "r730xd").Return(view, nil).Times(3)
	curves.EXPECT().Import(mock.Anything, server, "r730xd", "curve.yaml", "quieter").
		Return(rest.CurveRevision{ID: 4}, nil)
	curves.EXPECT().Rollback(mock.Anything, server, "r730xd", int64(0)).Return(nil)
	curves.EXPECT().Pin(mock.Anything, server, "r730xd").Return(nil)
	curves.EXPECT().Unpin(mock.Anything, server, "r730xd").Return(nil)
	curves.EXPECT().Learn(mock.Anything, server, "r730xd").Return(nil)
	curves.EXPECT().Unlearn(mock.Anything, server, "r730xd").Return(nil)

	for args, want := range map[string]string{
		"show r730xd":    "r730xd runs revision 2.",
		"history r730xd": "r730xd has no revisions.",
		"export r730xd":  "curve:\n",
		"import r730xd curve.yaml --reason quieter":  "Saved revision 4. r730xd runs it.",
		"rollback r730xd configured":                 "r730xd runs its template curve again.",
		"pin r730xd":                                 "r730xd's curve is pinned.",
		"unpin r730xd --server https://gpsu.example": "r730xd's curve is unpinned.",
		"learn r730xd":                               "Learning is enabled for r730xd.",
		"unlearn r730xd":                             "Learning is disabled for r730xd.",
	} {
		var out bytes.Buffer

		command := commandOver(t, &out, curves)
		command.SetArgs(splitArgs(args))

		require.NoError(t, command.ExecuteContext(t.Context()), args)
		assert.Contains(t, out.String(), want, args)
	}

	var out bytes.Buffer

	command := commandOver(t, &out, curves)
	command.SetOut(&out)
	command.SetArgs(nil)
	require.NoError(t, command.ExecuteContext(t.Context()))
	assert.Contains(t, out.String(), "Available Commands")
}

// TestCurveCommandFails covers settings that cannot be read. One is a
// revision. Another is the server. It also covers each request gpsu refuses.
func TestCurveCommandFails(t *testing.T) {
	t.Parallel()

	curves := mocks.NewMockCurves(t)
	curves.EXPECT().Show(mock.Anything, mock.Anything, mock.Anything).Return(rest.CurveView{}, client.ErrNotFound)
	curves.EXPECT().Import(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(rest.CurveRevision{}, client.ErrForbidden)
	curves.EXPECT().Rollback(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(client.ErrForbidden)
	curves.EXPECT().Pin(mock.Anything, mock.Anything, mock.Anything).Return(client.ErrForbidden)
	curves.EXPECT().Unpin(mock.Anything, mock.Anything, mock.Anything).Return(client.ErrForbidden)
	curves.EXPECT().Learn(mock.Anything, mock.Anything, mock.Anything).Return(client.ErrForbidden)
	curves.EXPECT().Unlearn(mock.Anything, mock.Anything, mock.Anything).Return(client.ErrForbidden)

	for args, want := range map[string]error{
		"rollback r730xd latest":          config.ErrInvalidSetting,
		"show r730xd --server gpsu":       config.ErrInvalidSetting,
		"history r730xd --server gpsu":    config.ErrInvalidSetting,
		"export r730xd --server gpsu":     config.ErrInvalidSetting,
		"import r730xd f --server gpsu":   config.ErrInvalidSetting,
		"rollback r730xd 2 --server gpsu": config.ErrInvalidSetting,
		"pin r730xd --server gpsu":        config.ErrInvalidSetting,
		"unpin r730xd --server gpsu":      config.ErrInvalidSetting,
		"show r730xd":                     client.ErrNotFound,
		"history r730xd":                  client.ErrNotFound,
		"export r730xd":                   client.ErrNotFound,
		"import r730xd curve.yaml":        client.ErrForbidden,
		"rollback r730xd 2":               client.ErrForbidden,
		"pin r730xd":                      client.ErrForbidden,
		"unpin r730xd":                    client.ErrForbidden,
		"learn r730xd":                    client.ErrForbidden,
		"unlearn r730xd":                  client.ErrForbidden,
		"learn r730xd --server gpsu":      config.ErrInvalidSetting,
		"unlearn r730xd --server gpsu":    config.ErrInvalidSetting,
	} {
		command := commandOver(t, &bytes.Buffer{}, curves)
		command.SetArgs(splitArgs(args))

		require.ErrorIs(t, command.ExecuteContext(t.Context()), want, args)
	}
}

// splitArgs splits a command line at its spaces.
//
// Parameters:
//   - line: the command line.
//
// Returns:
//   - []string: the arguments.
func splitArgs(line string) []string {
	return strings.Fields(line)
}
