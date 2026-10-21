// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package options

import (
	"bytes"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

// TestWriteString checks exact output, and that a failed write keeps both the
// sentinel and the cause in the chain.
func TestWriteString(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	require.NoError(t, WriteString(&out, "gpsu\n"))
	assert.Equal(t, "gpsu\n", out.String())

	err := WriteString(failingWriter{}, "gpsu\n")
	require.ErrorIs(t, err, ErrWriteOutput)
	require.ErrorIs(t, err, errClosed)
}
