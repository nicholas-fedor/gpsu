// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// openTemp opens a store in a new directory under the test's temporary
// directory, and closes it when the test ends.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *Store: the store.
//   - string: the database file.
func openTemp(t *testing.T) (*Store, string) {
	t.Helper()

	file := filepath.Join(t.TempDir(), "data", "gpsu.db")

	store, err := Open(t.Context(), file)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, store.Close()) })

	return store, file
}

// TestOpenMigrates covers a new database: its directory is created with
// owner-only permissions, every migration runs, and the connection settings
// apply.
func TestOpenMigrates(t *testing.T) {
	t.Parallel()

	store, file := openTemp(t)

	info, err := os.Stat(filepath.Dir(file))
	require.NoError(t, err)
	assert.Equal(t, dirMode, info.Mode().Perm())

	migrations, err := loadMigrations()
	require.NoError(t, err)

	var (
		version     int
		journalMode string
		foreignKeys int
	)

	require.NoError(t, store.db.QueryRowContext(t.Context(), "PRAGMA user_version").Scan(&version))
	require.NoError(t, store.db.QueryRowContext(t.Context(), "PRAGMA journal_mode").Scan(&journalMode))
	require.NoError(t, store.db.QueryRowContext(t.Context(), "PRAGMA foreign_keys").Scan(&foreignKeys))

	assert.Equal(t, len(migrations), version)
	assert.Equal(t, "wal", journalMode)
	assert.Equal(t, 1, foreignKeys)
}

// TestOpenAgain covers opening a migrated database: nothing runs twice.
func TestOpenAgain(t *testing.T) {
	t.Parallel()

	store, file := openTemp(t)
	require.NoError(t, store.Close())

	again, err := Open(t.Context(), file)
	require.NoError(t, err)
	require.NoError(t, again.Close())
}

// TestOpenRefusesNewerSchema covers a database migrated by a newer gpsu: it is
// refused and left as it is.
func TestOpenRefusesNewerSchema(t *testing.T) {
	t.Parallel()

	store, file := openTemp(t)
	_, err := store.db.ExecContext(t.Context(), "PRAGMA user_version = 99")
	require.NoError(t, err)
	require.NoError(t, store.Close())

	_, err = Open(t.Context(), file)
	require.ErrorIs(t, err, ErrNewerSchema)
}

// TestOpenFails covers a directory that cannot be created and a file that is
// not a database.
func TestOpenFails(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	require.NoError(t, os.WriteFile(blocker, []byte("not a directory"), 0o600))

	_, err := Open(t.Context(), filepath.Join(blocker, "gpsu.db"))
	require.Error(t, err)

	garbage := filepath.Join(dir, "garbage.db")
	require.NoError(t, os.WriteFile(garbage, []byte("this is not a SQLite database, not even close"), 0o600))

	_, err = Open(t.Context(), garbage)
	require.Error(t, err)
}
