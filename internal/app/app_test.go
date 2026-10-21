// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bytes"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/cmd/options"
)

// errBoom is a generic failure for exit code mapping.
var errBoom = errors.New("boom")

// TestCodeFor checks the exit code contract: 2 for invalid settings, 1 for
// everything else.
func TestCodeFor(t *testing.T) {
	t.Parallel()

	tests := []struct {
		err  error
		name string
		want int
	}{
		{name: "invalid setting", err: options.ErrInvalidSetting, want: exitInvalidSetting},
		{
			name: "wrapped invalid setting",
			err:  fmt.Errorf("interval: %w", options.ErrInvalidSetting),
			want: exitInvalidSetting,
		},
		{name: "other failure", err: errBoom, want: exitFailure},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, test.want, codeFor(test.err))
		})
	}
}

// TestRun checks one invocation end to end through the command tree, with
// explicit arguments so the test binary's flags never reach cobra.
func TestRun(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		wantStdout string
		wantStderr string
		args       []string
		wantCode   int
	}{
		{
			name:       "version",
			args:       []string{"version"},
			wantCode:   exitOK,
			wantStdout: options.Name + " ",
		},
		{
			name:       "no arguments prints help",
			args:       nil,
			wantCode:   exitOK,
			wantStdout: "Usage:",
		},
		{
			name:       "unknown command fails",
			args:       []string{"nope"},
			wantCode:   exitFailure,
			wantStderr: "unknown command",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var stdout, stderr bytes.Buffer

			code := execute(t.Context(), test.args, Output{Stdout: &stdout, Stderr: &stderr}, noEnv)

			assert.Equal(t, test.wantCode, code)
			assert.Contains(t, stdout.String(), test.wantStdout)
			assert.Contains(t, stderr.String(), test.wantStderr)
		})
	}
}

// noEnv is an empty environment, so tests never read the real one.
//
// Parameters:
//   - key: unused.
//
// Returns:
//   - string: always empty.
//   - bool: always false.
func noEnv(_ string) (string, bool) {
	return "", false
}
