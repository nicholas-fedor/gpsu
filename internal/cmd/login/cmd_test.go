// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package login

import (
	"bytes"
	"context"
	"io"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/client/login"
	"github.com/nicholas-fedor/gpsu/internal/client/login/mocks"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// noEnv is an empty environment.
//
// Returns:
//   - string: "".
//   - bool: false.
func noEnv(string) (string, bool) {
	return "", false
}

// TestLoginCommand covers the server flag reaching the sign-in. The prompt
// goes to stderr and the result to stdout.
func TestLoginCommand(t *testing.T) {
	t.Parallel()

	var out, prompt bytes.Buffer

	loginer := mocks.NewMockLoginer(t)
	loginer.EXPECT().
		Login(mock.Anything, mock.MatchedBy(func(server *url.URL) bool {
			return server.String() == "https://gpsu.example"
		}), mock.Anything).
		RunAndReturn(func(_ context.Context, _ *url.URL, w io.Writer) (login.Session, error) {
			_, _ = io.WriteString(w, "Open it.\n")

			return login.Session{Server: "https://gpsu.example", Name: "Nick", Role: auth.RoleAdmin}, nil
		})

	store := credentials.NewStore(filepath.Join(t.TempDir(), "credentials.json"))
	command := NewCommand(t.Context(), &out, &prompt, loginer, noEnv, store)
	command.SetArgs([]string{"--server", "https://gpsu.example"})

	require.NoError(t, command.ExecuteContext(t.Context()))
	assert.Equal(t, "Open it.\n", prompt.String())
	assert.Equal(t, "Signed in to https://gpsu.example as Nick (admin).\n", out.String())
}

// TestLoginCommandFails covers a missing server and a sign-in that fails. A
// missing server never reaches the sign-in.
func TestLoginCommandFails(t *testing.T) {
	t.Parallel()

	store := credentials.NewStore(filepath.Join(t.TempDir(), "credentials.json"))

	command := NewCommand(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, mocks.NewMockLoginer(t), noEnv, store)
	command.SetArgs(nil)
	command.SilenceErrors, command.SilenceUsage = true, true

	require.ErrorIs(t, command.ExecuteContext(t.Context()), config.ErrInvalidSetting)

	loginer := mocks.NewMockLoginer(t)
	loginer.EXPECT().Login(mock.Anything, mock.Anything, mock.Anything).Return(login.Session{}, login.ErrNoSignIn)

	command = NewCommand(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, loginer, noEnv, store)
	command.SetArgs([]string{"--server", "https://gpsu.example"})
	command.SilenceErrors, command.SilenceUsage = true, true

	require.ErrorIs(t, command.ExecuteContext(t.Context()), login.ErrNoSignIn)
}
