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

// files serves a valid configuration file and its password file.
//
// Parameters:
//   - name: the file name.
//
// Returns:
//   - []byte: the contents.
//   - error: [fs.ErrNotExist] for any other file.
func files(name string) ([]byte, error) {
	switch name {
	case "config.yaml":
		return []byte("servers:\n  - {name: a, host: h, username: u, password: {file: p}, template: quiet}\n"), nil
	case "p":
		return []byte("secret"), nil
	default:
		return nil, fs.ErrNotExist
	}
}

// TestServeCommand covers the resolved configuration reaching the daemon with
// --observe applied.
func TestServeCommand(t *testing.T) {
	t.Parallel()

	daemon := mocks.NewMockDaemon(t)
	daemon.EXPECT().
		Serve(mock.Anything, mock.MatchedBy(func(cfg *config.Serve) bool {
			return len(cfg.Targets) == 1 && cfg.Targets[0].Control.Observe
		})).
		Return(nil)

	command := NewCommand(t.Context(), daemon, noEnv, files)
	command.SetArgs([]string{"--config", "config.yaml", "--observe"})

	require.NoError(t, command.ExecuteContext(t.Context()))
}

// TestServeCommandErrors covers an invalid setting and a daemon failure. An
// invalid setting never reaches the daemon.
func TestServeCommandErrors(t *testing.T) {
	t.Parallel()

	command := NewCommand(t.Context(), mocks.NewMockDaemon(t), noEnv, files)
	command.SetArgs([]string{"--config", "missing.yaml"})
	command.SilenceErrors, command.SilenceUsage = true, true
	require.ErrorIs(t, command.ExecuteContext(t.Context()), config.ErrInvalidSetting)

	daemon := mocks.NewMockDaemon(t)
	daemon.EXPECT().Serve(mock.Anything, mock.Anything).Return(errPanicked)

	command = NewCommand(t.Context(), daemon, noEnv, files)
	command.SetArgs([]string{"--config", "config.yaml"})
	command.SilenceErrors, command.SilenceUsage = true, true
	require.ErrorIs(t, command.ExecuteContext(t.Context()), errPanicked)
}
