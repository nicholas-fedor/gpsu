// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// backend is a database the store tests run against.
type backend struct {
	// source returns the source of a new, empty database.
	source func(t *testing.T) string

	// driver is the database.
	driver Driver
}

// backends are the databases the store tests run against. SQLite always runs.
// The e2e build adds PostgreSQL in a container.
var backends = []backend{{driver: DriverSQLite, source: sqliteSource}}

// sqliteSource returns a database file in a directory that does not exist
// yet, under the test's temporary directory.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - string: the file.
func sqliteSource(t *testing.T) string {
	t.Helper()

	return filepath.Join(t.TempDir(), "data", "gpsu.db")
}

// storeOf opens and migrates a new database on a backend, closed when the
// test ends.
//
// Parameters:
//   - t: the test.
//   - database: the backend.
//
// Returns:
//   - *Store: the store.
func storeOf(t *testing.T, database backend) *Store {
	t.Helper()

	return openStore(t, database.driver, database.source(t))
}

// openStore opens and migrates a database, and closes it when the test ends.
//
// Parameters:
//   - t: the test.
//   - driver: the database.
//   - source: its source.
//
// Returns:
//   - *Store: the store.
func openStore(t *testing.T, driver Driver, source string) *Store {
	t.Helper()

	store, err := Open(t.Context(), driver, source)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, store.Close()) })

	return store
}

// TestOpenMigrates covers a new database: every migration runs and is
// recorded once.
func TestOpenMigrates(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			migrations, err := loadMigrations(store.dialect.migrationDir)
			require.NoError(t, err)

			var applied, version int

			require.NoError(t, store.db.QueryRowContext(t.Context(),
				"SELECT count(*), max(version) FROM schema_migrations").Scan(&applied, &version))
			assert.Equal(t, len(migrations), applied)
			assert.Equal(t, len(migrations), version)
		})
	}
}

// TestOpenAgain covers opening a migrated database: nothing runs twice.
func TestOpenAgain(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			driver, source := database.driver, database.source(t)

			first, err := Open(t.Context(), driver, source)
			require.NoError(t, err)
			require.NoError(t, first.Close())

			again := openStore(t, driver, source)

			migrations, err := loadMigrations(again.dialect.migrationDir)
			require.NoError(t, err)

			var applied int

			require.NoError(t, again.db.QueryRowContext(t.Context(), "SELECT count(*) FROM schema_migrations").
				Scan(&applied))
			assert.Len(t, migrations, applied)
		})
	}
}

// oneBehind undoes the newest migration, so the database is one migration
// behind. It follows the newest migration and changes with it.
//
// Parameters:
//   - t: the test.
//   - store: the store, at the newest schema.
func oneBehind(t *testing.T, store *Store) {
	t.Helper()

	for _, statement := range []string{
		"DROP TABLE curve_states", "DROP TABLE curve_revisions", "DELETE FROM schema_migrations WHERE version = 7",
	} {
		require.NoError(t, store.exec(t.Context(), store.db, statement))
	}
}

// TestOpenWithUpgrade covers the hook that runs before an upgrade. A new
// database runs no hook. An existing one a migration behind runs it with
// the store at its old schema. A hook that fails stops the upgrade and
// leaves the database as it was. Without a hook, the upgrade runs.
func TestOpenWithUpgrade(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			driver, source := database.driver, database.source(t)

			var upgrades []Upgrade

			record := func(_ context.Context, store *Store, upgrade Upgrade) error {
				assert.Equal(t, upgrade.From, store.Schema(), "the hook sees the old schema")

				upgrades = append(upgrades, upgrade)

				return nil
			}

			fresh, err := OpenWith(t.Context(), driver, source, record)
			require.NoError(t, err)
			assert.Empty(t, upgrades, "a new database is not upgraded")

			latest := fresh.Schema()
			oneBehind(t, fresh)

			require.NoError(t, fresh.Close())

			refusing := func(context.Context, *Store, Upgrade) error { return errors.New("no room") }

			_, err = OpenWith(t.Context(), driver, source, refusing)
			require.ErrorContains(t, err, "before upgrading from schema 6: no room")

			upgraded, err := OpenWith(t.Context(), driver, source, record)
			require.NoError(t, err)
			assert.Equal(t, []Upgrade{{From: latest - 1, To: latest}}, upgrades)
			assert.Equal(t, latest, upgraded.Schema())
			require.NoError(t, upgraded.Close())
		})
	}
}

// TestSnapshotBeforeUpgrade covers a backup taken by the upgrade hook, from
// a database one migration behind. A schema at or above MinSnapshotSchema is
// snapshotted for real, so a migration that changes a table a backup reads
// fails here and not on a live upgrade. Below it, the hook skips the
// snapshot as the daemon does.
func TestSnapshotBeforeUpgrade(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			driver, source := database.driver, database.source(t)

			fresh, err := Open(t.Context(), driver, source)
			require.NoError(t, err)
			assert.LessOrEqual(t, MinSnapshotSchema, fresh.Schema())

			_, err = fresh.Snapshot(t.Context())
			require.NoError(t, err, "the newest schema can be backed up")

			oneBehind(t, fresh)

			require.NoError(t, fresh.Close())

			snapshot := func(ctx context.Context, store *Store, upgrade Upgrade) error {
				if upgrade.From < MinSnapshotSchema {
					return nil
				}

				_, snapshotErr := store.Snapshot(ctx)

				return snapshotErr
			}

			upgraded, err := OpenWith(t.Context(), driver, source, snapshot)
			require.NoError(t, err)
			require.NoError(t, upgraded.Close())
		})
	}
}

// TestOpenRefusesNewerSchema covers a database migrated by a newer gpsu: it is
// refused and left as it is.
func TestOpenRefusesNewerSchema(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			driver, source := database.driver, database.source(t)

			store, err := Open(t.Context(), driver, source)
			require.NoError(t, err)
			require.NoError(t, store.exec(t.Context(), store.db,
				"INSERT INTO schema_migrations (version, applied_ms) VALUES (99, 0)"))
			require.NoError(t, store.Close())

			_, err = Open(t.Context(), driver, source)
			require.ErrorIs(t, err, ErrNewerSchema)
		})
	}
}

// TestOpenUnknownDriver covers a driver gpsu does not support.
func TestOpenUnknownDriver(t *testing.T) {
	t.Parallel()

	_, err := Open(t.Context(), "mysql", "")
	require.ErrorIs(t, err, ErrDriver)
}

// TestOpenSQLite covers what is particular to SQLite: its directory is
// created with owner-only permissions, and the connection settings apply.
func TestOpenSQLite(t *testing.T) {
	t.Parallel()

	file := sqliteSource(t)
	store := openStore(t, DriverSQLite, file)

	info, err := os.Stat(filepath.Dir(file))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(dirMode), info.Mode().Perm())

	var (
		journalMode string
		foreignKeys int
	)

	require.NoError(t, store.db.QueryRowContext(t.Context(), "PRAGMA journal_mode").Scan(&journalMode))
	require.NoError(t, store.db.QueryRowContext(t.Context(), "PRAGMA foreign_keys").Scan(&foreignKeys))
	assert.Equal(t, "wal", journalMode)
	assert.Equal(t, 1, foreignKeys)
}

// TestOpenSQLiteFails covers a directory that cannot be created and a file
// that is not a database.
func TestOpenSQLiteFails(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	require.NoError(t, os.WriteFile(blocker, []byte("not a directory"), 0o600))

	_, err := Open(t.Context(), DriverSQLite, filepath.Join(blocker, "gpsu.db"))
	require.Error(t, err)

	garbage := filepath.Join(dir, "garbage.db")
	require.NoError(t, os.WriteFile(garbage, []byte("this is not a SQLite database, not even close"), 0o600))

	_, err = Open(t.Context(), DriverSQLite, garbage)
	require.Error(t, err)
}

// TestOpenPostgresFails covers a URI that does not parse and a server that
// does not answer. The password never appears in the error.
func TestOpenPostgresFails(t *testing.T) {
	t.Parallel()

	_, err := Open(t.Context(), DriverPostgres, "postgres://gpsu:hunter2@[::1")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "hunter2")

	_, err = Open(t.Context(), DriverPostgres, "postgres://gpsu:hunter2@127.0.0.1:1/gpsu?connect_timeout=1")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "hunter2")
}

// TestRebind covers the placeholder rewriting of each database.
func TestRebind(t *testing.T) {
	t.Parallel()

	query := "SELECT $1, $2, $1, $10"
	assert.Equal(t, "SELECT ?1, ?2, ?1, ?10", dialects[DriverSQLite].rebind(query))
	assert.Equal(t, query, dialects[DriverPostgres].rebind(query))
}

// TestPingAndSchema covers a store that answers and knows its schema
// version, and a closed one that does not answer.
func TestPingAndSchema(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			require.NoError(t, store.Ping(t.Context()))
			assert.Positive(t, store.Schema())

			require.NoError(t, store.db.Close())
			require.Error(t, store.Ping(t.Context()))
		})
	}
}
