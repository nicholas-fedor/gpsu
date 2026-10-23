// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeFile writes a file and the directories above it.
//
// Parameters:
//   - t: the test.
//   - path: the file.
func writeFile(t *testing.T, path string) {
	t.Helper()

	require.NoError(t, os.MkdirAll(filepath.Dir(path), dirMode))
	require.NoError(t, os.WriteFile(path, []byte("old"), pageMode))
}

// TestGenerate covers the pages a tree produces: the index and one page per available command,
// each in a directory nested below its parent's, and none for hidden or deprecated commands. It
// also covers stale pages being removed with the directories they leave empty, while other files
// stay with their directories.
func TestGenerate(t *testing.T) {
	t.Parallel()

	out := filepath.Join(t.TempDir(), "cli-reference")

	writeFile(t, filepath.Join(out, "gone", indexFile))
	writeFile(t, filepath.Join(out, "gone", "deeper", indexFile))
	writeFile(t, filepath.Join(out, "kept", indexFile))
	writeFile(t, filepath.Join(out, "kept", "notes.md"))
	writeFile(t, filepath.Join(out, "group", "leaf", "old", indexFile))

	require.NoError(t, generate(newTestTree(), out))

	for _, name := range []string{
		indexFile,
		filepath.Join("group", indexFile),
		filepath.Join("group", "leaf", indexFile),
		filepath.Join("kept", "notes.md"),
	} {
		assert.FileExists(t, filepath.Join(out, name))
	}

	for _, name := range []string{
		"hidden", "old", "gone", filepath.Join("kept", indexFile), filepath.Join("group", "leaf", "old"),
	} {
		assert.NoFileExists(t, filepath.Join(out, name))
		assert.NoDirExists(t, filepath.Join(out, name))
	}

	assert.DirExists(t, filepath.Join(out, "kept"), "a directory with another file stays")
}

// TestGenerateFailures covers the setups generation reports instead of finishing: an output
// directory that cannot be created, a page path taken by a directory, and a command directory
// taken by a file.
func TestGenerateFailures(t *testing.T) {
	t.Parallel()

	// tests lists output setups and a fragment of each error.
	tests := []struct {
		// setup prepares the output directory and returns it.
		setup func(t *testing.T, dir string) string
		// name names the case.
		name string
		// want is a fragment of the error.
		want string
	}{
		{
			name: "output under a file",
			setup: func(t *testing.T, dir string) string {
				t.Helper()

				blocker := filepath.Join(dir, "blocker")
				require.NoError(t, os.WriteFile(blocker, []byte("not a directory"), pageMode))

				return filepath.Join(blocker, "cli-reference")
			},
			want: "create",
		},
		{
			name: "index path is a directory",
			setup: func(t *testing.T, dir string) string {
				t.Helper()

				require.NoError(t, os.MkdirAll(filepath.Join(dir, indexFile), dirMode))

				return dir
			},
			want: indexFile,
		},
		{
			name: "command directory is a file",
			setup: func(t *testing.T, dir string) string {
				t.Helper()

				require.NoError(t, os.WriteFile(filepath.Join(dir, "group"), []byte("not a directory"), pageMode))

				return dir
			},
			want: "create",
		},
		{
			name: "command page path is a directory",
			setup: func(t *testing.T, dir string) string {
				t.Helper()

				require.NoError(t, os.MkdirAll(filepath.Join(dir, "group", indexFile), dirMode))

				return dir
			},
			want: indexFile,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := generate(newTestTree(), tt.setup(t, t.TempDir()))
			require.ErrorContains(t, err, tt.want)
		})
	}
}

// TestPruneMissing covers an output directory that does not exist, whose listing is reported.
func TestPruneMissing(t *testing.T) {
	t.Parallel()

	err := prune(filepath.Join(t.TempDir(), "missing"), nil)
	require.ErrorIs(t, err, os.ErrNotExist)
	assert.Contains(t, err.Error(), "list pages")
}

// TestRemoveStaleFailures covers a stale page that cannot be removed. A
// directory holds its name and something else. The failure is reported and
// not skipped.
func TestRemoveStaleFailures(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, indexFile, "inside.md"))

	err := removeStale(dir)
	require.ErrorContains(t, err, "remove stale page")
	assert.FileExists(t, filepath.Join(dir, indexFile, "inside.md"))
}
