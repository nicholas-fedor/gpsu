// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package version

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/version"
)

// TestNewCommand covers the version line reaching stdout and extra arguments
// being rejected.
func TestNewCommand(t *testing.T) {
	t.Parallel()

	var out, want bytes.Buffer

	command := NewCommand(&out)
	command.SetArgs(nil)

	require.NoError(t, command.ExecuteContext(t.Context()))
	require.NoError(t, version.Write(&want))
	assert.Equal(t, want.String(), out.String())

	command.SetArgs([]string{"extra"})
	command.SilenceUsage, command.SilenceErrors = true, true
	require.Error(t, command.ExecuteContext(t.Context()))
}
