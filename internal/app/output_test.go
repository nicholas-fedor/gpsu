// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

// errClosed is the failure a broken diagnostic stream returns.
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

// TestStdStreams checks the process streams are the real ones.
func TestStdStreams(t *testing.T) {
	t.Parallel()

	out := stdStreams()

	assert.Same(t, os.Stdout, out.Stdout)
	assert.Same(t, os.Stderr, out.Stderr)
}

// TestWriteDiagnostic checks text reaches the stream, and a broken stream is
// tolerated because there is nowhere left to report the failure.
func TestWriteDiagnostic(t *testing.T) {
	t.Parallel()

	var sink bytes.Buffer

	writeDiagnostic(&sink, "hello\n")
	assert.Equal(t, "hello\n", sink.String())

	assert.NotPanics(t, func() { writeDiagnostic(failingWriter{}, "lost\n") })
}

// TestNewVersion checks the version command always has something to report.
func TestNewVersion(t *testing.T) {
	t.Parallel()

	assert.NotEmpty(t, newVersion())
}
