// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"testing/fstest"
	"time"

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

// clockMs is a recent time in Unix milliseconds. The store tests count their
// clocks from it. It is past what a 32-bit integer holds. The PostgreSQL
// backend therefore stores each time as the 64-bit value a real clock gives.
const clockMs = 1_795_900_000_000

// backends are the databases the store tests run against. SQLite always runs.
// The e2e build adds PostgreSQL in a container.
var backends = []backend{{driver: DriverSQLite, source: sqliteSource}}

// sqliteSource returns a database file in a directory that does not exist
// yet. That directory is under the test's temporary directory.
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

// storeOf opens and migrates a new database on a backend. It closes the store
// when the test ends.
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

// openStore opens and migrates a database. It closes the store when the test
// ends.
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

			migrations, err := loadMigrations(store.migrations)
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

			migrations, err := loadMigrations(again.migrations)
			require.NoError(t, err)

			var applied int

			require.NoError(t, again.db.QueryRowContext(t.Context(), "SELECT count(*) FROM schema_migrations").
				Scan(&applied))
			assert.Len(t, migrations, applied)
		})
	}
}

// upgradeOf returns a database's migrations before and after an upgrade.
// The newer set is gpsu's own. The older one leaves out its newest
// migration. While gpsu has a single migration, the newer set adds a small
// one of the test's own instead.
//
// Parameters:
//   - t: the test.
//   - driver: the database.
//
// Returns:
//   - older: the migrations before the upgrade.
//   - newer: the migrations after it.
//

func upgradeOf(t *testing.T, driver Driver) (older, newer fs.FS) {
	t.Helper()

	own, err := fs.Sub(migrationFiles, dialects[driver].migrationDir)
	require.NoError(t, err)

	entries, err := fs.ReadDir(own, ".")
	require.NoError(t, err)

	files := fstest.MapFS{}

	for _, entry := range entries {
		data, err := fs.ReadFile(own, entry.Name())
		require.NoError(t, err)

		files[entry.Name()] = &fstest.MapFile{Data: data}
	}

	if len(entries) > 1 {
		delete(files, entries[len(entries)-1].Name())

		return files, own
	}

	extended := maps.Clone(files)
	extended["0002_upgrade.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE upgrade_check (id INTEGER PRIMARY KEY);")}

	return files, extended
}

// TestOpenWithUpgrade covers the hook that runs before an upgrade. A new
// database runs no hook. An existing one a migration behind runs it with
// the store at its old schema. A hook that fails stops the upgrade and
// leaves the database as it was. Then the upgrade runs.
func TestOpenWithUpgrade(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			driver, source := database.driver, database.source(t)
			older, newer := upgradeOf(t, driver)

			var upgrades []Upgrade

			record := func(_ context.Context, store *Store, upgrade Upgrade) error {
				assert.Equal(t, upgrade.From, store.Schema(), "the hook sees the old schema")

				upgrades = append(upgrades, upgrade)

				return nil
			}

			fresh, err := openMigrating(t.Context(), driver, source, record, older)
			require.NoError(t, err)
			assert.Empty(t, upgrades, "a new database is not upgraded")

			before := fresh.Schema()
			require.NoError(t, fresh.Close())

			refusing := func(context.Context, *Store, Upgrade) error { return errors.New("no room") }

			_, err = openMigrating(t.Context(), driver, source, refusing, newer)
			require.ErrorContains(t, err, fmt.Sprintf("before upgrading from schema %d: no room", before))

			upgraded, err := openMigrating(t.Context(), driver, source, record, newer)
			require.NoError(t, err)
			assert.Equal(t, []Upgrade{{From: before, To: before + 1}}, upgrades)
			assert.Equal(t, before+1, upgraded.Schema())
			require.NoError(t, upgraded.Close())
		})
	}
}

// TestSnapshotBeforeUpgrade covers a backup the upgrade hook takes of a
// database one migration behind. The old schema is snapshotted for real. A
// migration that changes a table a backup reads then fails here and not on a
// live upgrade.
func TestSnapshotBeforeUpgrade(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			driver, source := database.driver, database.source(t)
			older, newer := upgradeOf(t, driver)

			fresh, err := openMigrating(t.Context(), driver, source, nil, older)
			require.NoError(t, err)
			require.NoError(t, fresh.Close())

			snapshot := func(ctx context.Context, store *Store, _ Upgrade) error {
				_, snapshotErr := store.Snapshot(ctx)

				return snapshotErr
			}

			upgraded, err := openMigrating(t.Context(), driver, source, snapshot, newer)
			require.NoError(t, err)
			require.NoError(t, upgraded.Close())
		})
	}
}

// TestLoadMigrations covers refusing migrations that are misnumbered or
// missing.
func TestLoadMigrations(t *testing.T) {
	t.Parallel()

	for name, files := range map[string]fstest.MapFS{
		"unnumbered": {"schema.sql": {Data: []byte("")}},
		"gap":        {"0001_a.sql": {Data: []byte("")}, "0003_b.sql": {Data: []byte("")}},
	} {
		_, err := loadMigrations(files)
		require.ErrorIs(t, err, errMigrationName, name)
	}

	_, err := loadMigrations(fstest.MapFS{"0001_a.sql": {Data: []byte(""), Mode: fs.ModeDir}})
	require.Error(t, err)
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

// TestOpenCurrent covers opening a database without migrating it. A missing
// file and a database gpsu never set up are refused. So is one at another
// schema. None of them is created or changed.
func TestOpenCurrent(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			driver, source := database.driver, database.source(t)

			if driver == DriverSQLite {
				_, err := OpenCurrent(t.Context(), driver, source)
				require.ErrorIs(t, err, ErrNoDatabase)

				_, err = os.Stat(source)
				require.ErrorIs(t, err, fs.ErrNotExist, "nothing is created")

				require.NoError(t, os.MkdirAll(filepath.Dir(source), 0o750))
				require.NoError(t, os.WriteFile(source, nil, 0o600))

				_, err = OpenCurrent(t.Context(), driver, source)
				require.ErrorIs(t, err, ErrNoDatabase)
				require.NoError(t, os.Remove(source))
			}

			store, err := Open(t.Context(), driver, source)
			require.NoError(t, err)
			require.NoError(t, store.Close())

			current, err := OpenCurrent(t.Context(), driver, source)
			require.NoError(t, err)
			assert.Positive(t, current.Schema())

			// The version table changes through the open store. Neither Open
			// nor OpenCurrent runs in between.
			for _, step := range []struct {
				want      error
				statement string
			}{
				{ErrOlderSchema, "UPDATE schema_migrations SET version = 0 - version WHERE version = $1"},
				{ErrNewerSchema, "UPDATE schema_migrations SET version = 99 WHERE version = 0 - $1"},
			} {
				require.NoError(t, current.exec(t.Context(), current.db, step.statement, current.Schema()))

				_, err = OpenCurrent(t.Context(), driver, source)
				require.ErrorIs(t, err, step.want)
			}

			require.NoError(t, current.Close())
		})
	}

	_, err := OpenCurrent(t.Context(), "mysql", "")
	require.ErrorIs(t, err, ErrDriver)
}

// TestOpenUnknownDriver covers a driver gpsu does not support.
func TestOpenUnknownDriver(t *testing.T) {
	t.Parallel()

	_, err := Open(t.Context(), "mysql", "")
	require.ErrorIs(t, err, ErrDriver)
}

// TestOpenSQLite covers what is particular to SQLite. Its directory is
// created with owner-only permissions. The connection settings apply.
func TestOpenSQLite(t *testing.T) {
	t.Parallel()

	file := sqliteSource(t)
	store := openStore(t, DriverSQLite, file)

	info, err := os.Stat(filepath.Dir(file))
	require.NoError(t, err)
	// Windows has no Unix permission bits. Go reports every file there as 0666
	// and every directory as 0777.
	if runtime.GOOS != "windows" {
		assert.Equal(t, os.FileMode(dirMode), info.Mode().Perm())
	}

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

// TestPingAndSchema covers a store that answers and knows its schema version
// and a closed one that does not answer.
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

// TestInTx covers a transaction that commits, one whose work fails, and one
// whose context ends. A context that ends rolls the transaction back before
// inTx does, so the error must not carry [sql.ErrTxDone].
func TestInTx(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			_, err := store.db.ExecContext(t.Context(), "CREATE TABLE tx_probe (n INTEGER)")
			require.NoError(t, err)

			count := func() int {
				var n int

				require.NoError(t, store.db.QueryRowContext(t.Context(), "SELECT count(*) FROM tx_probe").Scan(&n))

				return n
			}

			err = store.inTx(t.Context(), nil, "probe", func(tx *sql.Tx) error {
				return store.exec(t.Context(), tx, "INSERT INTO tx_probe (n) VALUES ($1)", 1)
			})
			require.NoError(t, err)
			assert.Equal(t, 1, count())

			failed := errors.New("work failed")
			err = store.inTx(t.Context(), nil, "probe", func(tx *sql.Tx) error {
				require.NoError(t, store.exec(t.Context(), tx, "INSERT INTO tx_probe (n) VALUES ($1)", 2))

				return failed
			})
			require.ErrorIs(t, err, failed)
			require.EqualError(t, err, "store: probe: work failed")
			assert.Equal(t, 1, count())

			ctx, cancel := context.WithCancel(t.Context())
			err = store.inTx(ctx, nil, "probe", func(tx *sql.Tx) error {
				require.NoError(t, store.exec(ctx, tx, "INSERT INTO tx_probe (n) VALUES ($1)", 3))
				cancel()

				// database/sql rolls the transaction back once it sees the
				// context end. A probe on a live context reports when it has.
				require.Eventually(t, func() bool {
					_, probeErr := tx.ExecContext(context.WithoutCancel(ctx), "SELECT 1")

					return errors.Is(probeErr, sql.ErrTxDone)
				}, 5*time.Second, time.Millisecond)

				return ctx.Err()
			})
			require.ErrorIs(t, err, context.Canceled)
			require.NotErrorIs(t, err, sql.ErrTxDone)
			assert.Equal(t, 1, count())
		})
	}
}
