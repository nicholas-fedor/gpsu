// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/serve/mocks"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// errPanicked stands in for a daemon failure.
var errPanicked = errors.New("panicked")

// noEnv is an empty environment.
//
// Parameters:
//   - key: unused.
//
// Returns:
//   - string: always empty.
//   - bool: always false.
func noEnv(string) (string, bool) {
	return "", false
}

// files holds no file.
//
// Returns:
//   - []byte: nil.
//   - error: [fs.ErrNotExist].
func files(string) ([]byte, error) {
	return nil, fs.ErrNotExist
}

// env sets only the public URL.
//
// Parameters:
//   - key: the variable.
//
// Returns:
//   - string: the public URL for GPSU_PUBLIC_URL.
//   - bool: true for GPSU_PUBLIC_URL.
func env(key string) (string, bool) {
	if key == "GPSU_PUBLIC_URL" {
		return "https://gpsu.example", true
	}

	return "", false
}

// TestServeCommand covers the resolved startup settings reaching the daemon
// with --passive applied. A flag overrides the environment.
func TestServeCommand(t *testing.T) {
	t.Parallel()

	daemon := mocks.NewMockDaemon(t)
	daemon.EXPECT().
		Serve(mock.Anything, mock.MatchedBy(func(cfg *config.Serve) bool {
			return cfg.MetricsListen == ":9000" && cfg.Passive
		})).
		Return(nil)

	command := NewCommand(t.Context(), daemon, env, files)
	command.SetArgs([]string{"--metrics-listen", ":9000", "--passive"})

	require.NoError(t, command.ExecuteContext(t.Context()))
}

// TestServeCommandErrors covers an invalid setting and a daemon failure. An
// invalid setting never reaches the daemon.
func TestServeCommandErrors(t *testing.T) {
	t.Parallel()

	command := NewCommand(t.Context(), mocks.NewMockDaemon(t), noEnv, files)
	command.SetArgs(nil)
	command.SilenceErrors, command.SilenceUsage = true, true
	require.ErrorIs(t, command.ExecuteContext(t.Context()), config.ErrInvalidSetting)

	daemon := mocks.NewMockDaemon(t)
	daemon.EXPECT().Serve(mock.Anything, mock.Anything).Return(errPanicked)

	command = NewCommand(t.Context(), daemon, env, files)
	command.SetArgs(nil)
	command.SilenceErrors, command.SilenceUsage = true, true
	require.ErrorIs(t, command.ExecuteContext(t.Context()), errPanicked)
}
