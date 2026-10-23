// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package logout

import (
	"bytes"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/client/login/mocks"
)

// TestLogoutCommand covers forgetting the sign-in and saying so. It also
// covers a sign-in that cannot be forgotten.
func TestLogoutCommand(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	loginer := mocks.NewMockLoginer(t)
	loginer.EXPECT().Logout().Return("https://gpsu.example", nil).Once()
	loginer.EXPECT().Logout().Return("", errors.New("read-only")).Once()

	command := NewCommand(&out, loginer)
	command.SetArgs(nil)

	require.NoError(t, command.ExecuteContext(t.Context()))
	assert.Equal(t, "Signed out of https://gpsu.example.\n", out.String())

	command = NewCommand(&out, loginer)
	command.SetArgs(nil)
	command.SilenceErrors, command.SilenceUsage = true, true

	require.Error(t, command.ExecuteContext(t.Context()))
}
