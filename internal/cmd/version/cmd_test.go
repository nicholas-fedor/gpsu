// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package version

import (
	"bytes"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/cmd/options"
)

// errClosed is the failure a broken output stream returns.
var errClosed = errors.New("closed")

// failingWriter rejects every write.
type failingWriter struct{}

// Write fails without writing.
//
// Parameters:
//   - p: ignored bytes.
//
// Returns:
//   - int: always 0.
//   - error: always errClosed.
func (failingWriter) Write(_ []byte) (int, error) {
	return 0, errClosed
}

// TestNewCommand checks the exact version line and that extra arguments are
// rejected.
func TestNewCommand(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	command := NewCommand(&out, "v1.2.3")
	command.SetArgs(nil)

	require.NoError(t, command.ExecuteContext(t.Context()))
	assert.Equal(t, "gpsu v1.2.3\n", out.String())

	command.SetArgs([]string{"extra"})
	command.SilenceUsage = true
	command.SilenceErrors = true
	require.Error(t, command.ExecuteContext(t.Context()))
}

// TestNewCommandWriteFailure checks a broken stdout is reported, not ignored.
func TestNewCommandWriteFailure(t *testing.T) {
	t.Parallel()

	command := NewCommand(failingWriter{}, "v1.2.3")
	command.SetArgs(nil)
	command.SilenceUsage = true
	command.SilenceErrors = true

	require.ErrorIs(t, command.ExecuteContext(t.Context()), options.ErrWriteOutput)
}
