// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package password

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/password/mocks"
)

// referenceHash is a hash from the reference argon2 command.
const referenceHash = "$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$QKHrg5tayLGcN+Y0HVPNaBqykOVLUxlMkZycXE1uWRM"

// TestHashCommand covers writing the hash on its own line. It also covers a
// password the hasher refuses.
func TestHashCommand(t *testing.T) {
	t.Parallel()

	hash, err := password.Parse(referenceHash)
	require.NoError(t, err)

	var out bytes.Buffer

	hasher := mocks.NewMockHasher(t)
	hasher.EXPECT().Hash().Return(hash, nil).Once()
	hasher.EXPECT().Hash().Return(password.Hash{}, password.ErrTooShort).Once()

	command := NewCommand(&out, hasher)
	command.SetArgs([]string{"hash"})

	require.NoError(t, command.ExecuteContext(t.Context()))
	assert.Equal(t, referenceHash+"\n", out.String())

	command = NewCommand(&out, hasher)
	command.SetArgs([]string{"hash"})
	command.SilenceErrors, command.SilenceUsage = true, true

	require.ErrorIs(t, command.ExecuteContext(t.Context()), password.ErrTooShort)
}
