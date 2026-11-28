// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package util

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeString returns a write function that writes text.
//
// Parameters:
//   - text: the contents.
//
// Returns:
//   - func(io.Writer) error: the write function.
func writeString(text string) func(io.Writer) error {
	return func(w io.Writer) error {
		_, err := io.WriteString(w, text)

		return err
	}
}

// TestWriteFileAtomic covers writing a new file and replacing one. The file
// gets its permissions and no temporary file is left behind.
func TestWriteFileAtomic(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")

	require.NoError(t, WriteFileAtomic(path, 0o600, writeString("first")))
	require.NoError(t, WriteFileAtomic(path, 0o600, writeString("second")))

	contents, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "second", string(contents))

	info, err := os.Stat(path)
	require.NoError(t, err)
	// Windows has no Unix permission bits. Go reports every file there as 0666
	// and every directory as 0777.
	if runtime.GOOS != "windows" {
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1)
}

// TestWriteFileAtomicFails covers a write that fails and a directory that
// does not exist. Neither touches the target or leaves a temporary file.
func TestWriteFileAtomicFails(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	require.NoError(t, os.WriteFile(path, []byte("kept"), 0o600))

	errWrite := errors.New("disk full")

	err := WriteFileAtomic(path, 0o600, func(io.Writer) error { return errWrite })
	require.ErrorIs(t, err, errWrite)

	contents, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "kept", string(contents))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1)

	err = WriteFileAtomic(filepath.Join(dir, "missing", "state.json"), 0o600, writeString("x"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

// TestSyncDirFails covers a directory that cannot be opened. Windows can't
// flush a directory, so syncDir does nothing there.
func TestSyncDirFails(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("syncDir does nothing on Windows")
	}

	require.ErrorIs(t, syncDir(filepath.Join(t.TempDir(), "missing")), os.ErrNotExist)
}
