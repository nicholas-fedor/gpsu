// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"bytes"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/client/status"
	"github.com/nicholas-fedor/gpsu/internal/client/status/mocks"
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

// nowhere returns a store without a sign-in.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *credentials.Store: the store.
func nowhere(t *testing.T) *credentials.Store {
	t.Helper()

	return credentials.NewStore(filepath.Join(t.TempDir(), "credentials.json"))
}

// TestStatusCommand covers the resolved settings reaching the reporter. The
// flag wins over the environment. The table reaches stdout.
func TestStatusCommand(t *testing.T) {
	t.Parallel()

	var out, want bytes.Buffer

	report := status.Report{At: time.Unix(1_000_000, 0), Servers: nil}
	require.NoError(t, status.Write(&want, report))

	reporter := mocks.NewMockReporter(t)
	reporter.EXPECT().
		Report(mock.Anything, mock.MatchedBy(func(cfg client.Config) bool {
			return cfg.Server.String() == "https://other.example" && cfg.Tokens == client.Static("gpsu_secret")
		})).
		Return(report, nil)

	command := NewCommand(t.Context(), &out, reporter, env, nowhere(t))
	command.SetArgs([]string{"--server", "https://other.example"})

	require.NoError(t, command.ExecuteContext(t.Context()))
	assert.Equal(t, want.String(), out.String())
}

// TestStatusCommandFails covers a setting that fails validation and a
// request that fails. A setting that fails validation never reaches the
// reporter.
func TestStatusCommandFails(t *testing.T) {
	t.Parallel()

	command := NewCommand(t.Context(), &bytes.Buffer{}, mocks.NewMockReporter(t), env, nowhere(t))
	command.SetArgs([]string{"--server", "gpsu.example"})
	command.SilenceErrors, command.SilenceUsage = true, true

	require.ErrorIs(t, command.ExecuteContext(t.Context()), config.ErrInvalidSetting)

	reporter := mocks.NewMockReporter(t)
	reporter.EXPECT().Report(mock.Anything, mock.Anything).Return(status.Report{}, client.ErrUnauthorized)

	command = NewCommand(t.Context(), &bytes.Buffer{}, reporter, env, nowhere(t))
	command.SetArgs(nil)
	command.SilenceErrors, command.SilenceUsage = true, true

	err := command.ExecuteContext(t.Context())
	require.ErrorIs(t, err, client.ErrUnauthorized)
	assert.NotErrorIs(t, err, config.ErrInvalidSetting)
}
