// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"io"
	"os"
)

// Output holds the streams a gpsu invocation writes to.
type Output struct {
	// Stdout receives command output.
	Stdout io.Writer

	// Stderr receives diagnostics and logs.
	Stderr io.Writer
}

// stdStreams returns the process standard streams.
//
// Returns:
//   - Output: stdout and stderr.
func stdStreams() Output {
	return Output{
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	}
}

// writeDiagnostic writes text and drops a failure to write.
//
// The diagnostic stream is already the failure channel, so a write error
// cannot be reported further.
//
// Parameters:
//   - writer: destination stream.
//   - text: exact bytes to write.
func writeDiagnostic(writer io.Writer, text string) {
	_, err := io.WriteString(writer, text)
	if err != nil {
		return
	}
}
