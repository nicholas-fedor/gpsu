// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/client"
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

// TestStatusCommand covers the resolved settings reaching the reporter,
// with the flag winning over the environment. The table reaches stdout.
func TestStatusCommand(t *testing.T) {
	t.Parallel()

	var out, want bytes.Buffer

	report := status.Report{At: time.Unix(1_000_000, 0), Servers: nil}
	require.NoError(t, status.Write(&want, report))

	reporter := mocks.NewMockReporter(t)
	reporter.EXPECT().
		Report(mock.Anything, mock.MatchedBy(func(cfg client.Config) bool {
			return cfg.Server.String() == "https://other.example" && cfg.Token.Reveal() == "gpsu_secret"
		})).
		Return(report, nil)

	command := NewCommand(t.Context(), &out, reporter, env)
	command.SetArgs([]string{"--server", "https://other.example"})

	require.NoError(t, command.ExecuteContext(t.Context()))
	assert.Equal(t, want.String(), out.String())
}

// TestStatusCommandFails covers a setting that fails validation, which never
// reaches the reporter, and a request that fails.
func TestStatusCommandFails(t *testing.T) {
	t.Parallel()

	command := NewCommand(t.Context(), &bytes.Buffer{}, mocks.NewMockReporter(t), env)
	command.SetArgs([]string{"--server", "gpsu.example"})
	command.SilenceErrors, command.SilenceUsage = true, true

	require.ErrorIs(t, command.ExecuteContext(t.Context()), config.ErrInvalidSetting)

	reporter := mocks.NewMockReporter(t)
	reporter.EXPECT().Report(mock.Anything, mock.Anything).Return(status.Report{}, client.ErrUnauthorized)

	command = NewCommand(t.Context(), &bytes.Buffer{}, reporter, env)
	command.SetArgs(nil)
	command.SilenceErrors, command.SilenceUsage = true, true

	err := command.ExecuteContext(t.Context())
	require.ErrorIs(t, err, client.ErrUnauthorized)
	assert.NotErrorIs(t, err, config.ErrInvalidSetting)
}
