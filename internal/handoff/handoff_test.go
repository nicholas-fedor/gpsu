// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package handoff

import (
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// failingWriter rejects every write.
type failingWriter struct{}

// Write fails without writing.
//
// Parameters:
//   - p: ignored bytes.
//
// Returns:
//   - int: always 0.
//   - error: always io.ErrClosedPipe.
func (failingWriter) Write(_ []byte) (int, error) {
	return 0, io.ErrClosedPipe
}

// TestWrite covers the message naming the BMC. It also covers a broken
// stream.
func TestWrite(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	require.NoError(t, Write(&out, Result{Address: "idrac.example"}))
	assert.Equal(t, "The iDRAC at idrac.example controls the fans again.\n", out.String())
	require.Error(t, Write(failingWriter{}, Result{Address: "idrac.example"}))
}
