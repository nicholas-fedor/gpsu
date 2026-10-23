// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRun covers the exit codes of a run. They are success, a failed
// generation, and bad flags.
func TestRun(t *testing.T) {
	t.Parallel()

	tests := []struct {
		args       func(dir string) []string
		name       string
		wantStderr string
		want       int
	}{
		{
			name:       "writes the pages",
			args:       func(dir string) []string { return []string{"-out", filepath.Join(dir, "cli-reference")} },
			want:       0,
			wantStderr: "",
		},
		{
			name:       "output under a file",
			args:       func(dir string) []string { return []string{"-out", filepath.Join(dir, "go.mod", "cli-reference")} },
			want:       exitFailure,
			wantStderr: "docgen:",
		},
		{
			name:       "unknown flag",
			args:       func(string) []string { return []string{"-no-such-flag"} },
			want:       exitUsage,
			wantStderr: "flag provided but not defined",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), pageMode))

			var stderr bytes.Buffer

			assert.Equal(t, tt.want, run(tt.args(dir), &stderr))
			assert.Contains(t, stderr.String(), tt.wantStderr)
		})
	}
}

// TestDocument covers the pages of gpsu's real command tree. A change to the
// shipped commands therefore shows up here.
func TestDocument(t *testing.T) {
	t.Parallel()

	out := t.TempDir()
	require.NoError(t, generate(document(), out))

	for _, dir := range []string{"", "completion/bash", "curve/show", "mode", "password/hash", "probe", "serve"} {
		assert.FileExists(t, filepath.Join(out, filepath.FromSlash(dir), indexFile))
	}

	assert.NoDirExists(t, filepath.Join(out, "help"), "the help command gets no page")

	probe, err := os.ReadFile(filepath.Join(out, "probe", indexFile))
	require.NoError(t, err)
	assert.Contains(t, string(probe), "| `--cipher-suites` | string | `17,3` |")
}

// TestReferenceIsCurrent covers the CLI reference in the docs site. The pages
// gpsu's command tree generates now must match the committed pages under
// docs/content/usage/cli-reference file for file. No page may be missing and none
// may be left over. Run task docs to bring the pages up to date.
func TestReferenceIsCurrent(t *testing.T) {
	t.Parallel()

	out := t.TempDir()
	require.NoError(t, generate(document(), out))

	want := readTree(t, out)
	got := readTree(t, filepath.Join("..", "..", "docs", "content", "usage", "cli-reference"))

	require.NotEmpty(t, want)

	for name, page := range want {
		assert.Equal(t, page, got[name], "%s is stale or missing (run task docs)", name)
	}

	for name := range got {
		_, ok := want[name]
		assert.True(t, ok, "%s documents no command (run task docs)", name)
	}
}

// readTree returns the text of every file below a directory by its
// slash-separated path relative to the directory.
//
// Parameters:
//   - t: the test.
//   - dir: the directory.
//
// Returns:
//   - map[string]string: the files' text by path.
func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()

	files := map[string]string{}

	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return walkErr
		}

		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}

		rel, relErr := filepath.Rel(dir, path)
		if relErr != nil {
			return relErr
		}

		files[filepath.ToSlash(rel)] = string(data)

		return nil
	})
	require.NoError(t, err)

	return files
}
