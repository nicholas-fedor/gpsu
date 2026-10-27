// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package owner

import (
	"bytes"
	"io/fs"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/owner"
	"github.com/nicholas-fedor/gpsu/internal/owner/mocks"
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

// files holds no file.
//
// Returns:
//   - []byte: nil.
//   - error: [fs.ErrNotExist].
func files(string) ([]byte, error) {
	return nil, fs.ErrNotExist
}

// TestResetCommand covers owner reset. It reads the startup settings and
// prints the owner's link. Without an owner it fails. Settings that do not
// resolve fail before any reset.
func TestResetCommand(t *testing.T) {
	t.Parallel()

	resetter := mocks.NewMockResetter(t)
	resetter.EXPECT().ResetOwner(mock.Anything, mock.MatchedBy(func(cfg *config.Serve) bool {
		return cfg.API.PublicURL != nil && cfg.API.PublicURL.Host == "gpsu.example"
	})).Return(owner.Reset{
		Expires: time.Date(2026, time.October, 25, 7, 0, 0, 0, time.UTC), Username: "nick",
		URL: "https://gpsu.example/auth/setup/SECRET",
	}, nil).Once()
	resetter.EXPECT().ResetOwner(mock.Anything, mock.Anything).Return(owner.Reset{}, owner.ErrNoOwner).Once()

	var out bytes.Buffer

	run := func(args ...string) error {
		command := NewCommand(t.Context(), &out, resetter, noEnv, files)
		command.SetArgs(args)
		command.SilenceErrors, command.SilenceUsage = true, true

		return command.ExecuteContext(t.Context())
	}

	require.NoError(t, run("reset", "--public-url", "https://gpsu.example"))
	assert.Contains(t, out.String(), "gpsu's owner is nick.")
	assert.Contains(t, out.String(), "https://gpsu.example/auth/setup/SECRET\n")

	require.ErrorIs(t, run("reset", "--public-url", "https://gpsu.example"), owner.ErrNoOwner)
	require.ErrorIs(t, run("reset", "--public-url", "https://gpsu.example", "--seal-key-file", "missing"),
		config.ErrInvalidSetting)
}
