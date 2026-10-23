// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package mode

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/client/mode"
	"github.com/nicholas-fedor/gpsu/internal/client/mode/mocks"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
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

// commandOver returns the mode command over a changer. It has no stored
// sign-in.
//
// Parameters:
//   - t: the test.
//   - out: where the result goes.
//   - changer: changes the mode.
//
// Returns:
//   - *cobra.Command: the command.
func commandOver(t *testing.T, out *bytes.Buffer, changer mode.Changer) *cobra.Command {
	t.Helper()

	store := credentials.NewStore(filepath.Join(t.TempDir(), "credentials.json"))
	command := NewCommand(t.Context(), out, changer, env, store)
	command.SilenceErrors, command.SilenceUsage = true, true

	return command
}

// TestModeCommand covers the arguments reaching the changer as a change. The
// settings are resolved. The result reaches stdout.
func TestModeCommand(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	changer := mocks.NewMockChanger(t)
	changer.EXPECT().
		Change(mock.Anything, mock.MatchedBy(func(cfg client.Config) bool {
			return cfg.Server.String() == "https://gpsu.example"
		}), mode.Request{Server: "r730xd", Mode: mode.ModeCurve, Percent: 0, For: 0}).
		Return(mode.Result{Server: "r730xd", Mode: mode.ModeCurve}, nil)

	command := commandOver(t, &out, changer)
	command.SetArgs([]string{"r730xd", "curve"})

	require.NoError(t, command.ExecuteContext(t.Context()))
	assert.Equal(t, "r730xd follows its curve again.\n", out.String())
}

// TestModeCommandFails covers arguments that ask for no change and a change
// gpsu refuses. Arguments that ask for no change never reach the changer.
func TestModeCommandFails(t *testing.T) {
	t.Parallel()

	command := commandOver(t, &bytes.Buffer{}, mocks.NewMockChanger(t))
	command.SetArgs([]string{"r730xd", "fast"})

	require.ErrorIs(t, command.ExecuteContext(t.Context()), config.ErrInvalidSetting)

	changer := mocks.NewMockChanger(t)
	changer.EXPECT().Change(mock.Anything, mock.Anything, mock.Anything).Return(mode.Result{}, client.ErrForbidden)

	command = commandOver(t, &bytes.Buffer{}, changer)
	command.SetArgs([]string{"r730xd", "idrac"})

	require.ErrorIs(t, command.ExecuteContext(t.Context()), client.ErrForbidden)
}
