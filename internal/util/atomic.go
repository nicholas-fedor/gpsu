// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package util

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// WriteFileAtomic writes a file whole or not at all. It writes a temporary
// file beside the target and flushes it to disk. It then renames it into
// place and flushes the directory. That way the rename survives a crash.
//
// Parameters:
//   - path: the file. Its directory must exist.
//   - perm: the file's permissions.
//   - write: writes the file's contents.
//
// Returns:
//   - error: a failure to write, flush, or rename. The target is unchanged
//     unless the failure is in flushing the directory.
func WriteFileAtomic(path string, perm fs.FileMode, write func(io.Writer) error) error {
	dir := filepath.Dir(path)

	temp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return fmt.Errorf("create a temporary file: %w", err)
	}

	defer func() { _ = os.Remove(temp.Name()) }()

	err = temp.Chmod(perm)
	if err == nil {
		err = write(temp)
	}

	if err == nil {
		err = temp.Sync()
	}

	err = errors.Join(err, temp.Close())
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	err = os.Rename(temp.Name(), path)
	if err != nil {
		return fmt.Errorf("rename into %s: %w", path, err)
	}

	return syncDir(dir)
}

// syncDir flushes a directory's entries to disk. Windows cannot flush a
// directory. NTFS journals the rename itself. On Windows it does nothing.
//
// Parameters:
//   - dir: the directory.
//
// Returns:
//   - error: a failure to open or flush the directory.
func syncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}

	handle, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open %s: %w", dir, err)
	}

	err = errors.Join(handle.Sync(), handle.Close())
	if err != nil {
		return fmt.Errorf("flush %s: %w", dir, err)
	}

	return nil
}
