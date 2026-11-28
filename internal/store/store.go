// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Upgrade is a database's pending migration from one schema to another.
type Upgrade struct {
	// From is the schema the database has.
	From int

	// To is the schema this gpsu migrates it to.
	To int
}

// BeforeMigrate runs before an existing database is migrated. The store is
// still at its old schema.
//
// Parameters:
//   - ctx: cancellation.
//   - store: the store at the old schema.
//   - upgrade: the schemas it moves between.
//
// Returns:
//   - error: a failure that stops the upgrade.
type BeforeMigrate func(ctx context.Context, store *Store, upgrade Upgrade) error

// Store is an open, migrated database.
type Store struct {
	// db is the database.
	db *sql.DB

	// migrations are the database's migration files.
	migrations fs.FS

	// series caches the IDs of series already stored. A tick's readings then
	// need no lookups.
	series map[seriesRef]seriesEntry

	// dialect is what differs for the database.
	dialect dialect

	// seriesMu guards series.
	seriesMu sync.Mutex

	// schema is the schema version the store migrated to.
	schema int
}

// createMigrations creates the table of applied migrations. Both databases
// accept it as it is.
const createMigrations = `CREATE TABLE IF NOT EXISTS schema_migrations (
	version    INTEGER PRIMARY KEY,
	applied_ms BIGINT  NOT NULL
)`

// Store errors.
var (
	// ErrNewerSchema reports a database migrated by a newer gpsu.
	ErrNewerSchema = errors.New("store: database schema is newer than this gpsu")

	// ErrDriver reports a driver gpsu does not support.
	ErrDriver = errors.New("store: unknown driver")

	// ErrNoDatabase reports a database gpsu serve has not set up.
	ErrNoDatabase = errors.New("store: no gpsu database here")

	// ErrOlderSchema reports a database this gpsu would migrate.
	ErrOlderSchema = errors.New("store: database schema is older than this gpsu")

	// errMigrationName reports a migration file not named NNNN_name.sql.
	errMigrationName = errors.New("migration file name must start with its number")

	// errURI reports a PostgreSQL URI that does not parse. The URI holds
	// credentials. The error therefore never includes it.
	errURI = errors.New("invalid connection URI")
)

// migrationFiles are the embedded migrations of every database.
//
//go:embed migrations
var migrationFiles embed.FS

// Open opens a database and migrates it.
//
// Parameters:
//   - ctx: cancellation for connecting and migrating.
//   - driver: the database.
//   - source: the SQLite file, or the PostgreSQL connection URI.
//
// Returns:
//   - *Store: the store.
//   - error: [ErrDriver], [ErrNewerSchema], or a failure to open, connect,
//     or migrate.
func Open(ctx context.Context, driver Driver, source string) (*Store, error) {
	return OpenWith(ctx, driver, source, nil)
}

// OpenWith opens a database and migrates it. An existing database with
// migrations to run calls before first. The store is still at its old
// schema then. A failure there leaves the database as it was.
//
// Parameters:
//   - ctx: cancellation for connecting and migrating.
//   - driver: the database.
//   - source: the SQLite file, or the PostgreSQL connection URI.
//   - before: runs before an upgrade, or nil. It can back the database up.
//
// Returns:
//   - *Store: the store.
//   - error: [ErrDriver], [ErrNewerSchema], a failure in before, or a
//     failure to open, connect, or migrate.
func OpenWith(ctx context.Context, driver Driver, source string, before BeforeMigrate) (*Store, error) {
	dialect, ok := dialects[driver]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrDriver, driver)
	}

	migrations, err := fs.Sub(migrationFiles, dialect.migrationDir)
	if err != nil {
		return nil, fmt.Errorf("store: %s: migrations: %w", driver, err)
	}

	return openMigrating(ctx, driver, source, before, migrations)
}

// OpenCurrent opens a database gpsu serve set up and migrated. It never
// creates or migrates one. A command that runs beside gpsu serve then
// changes only the database that gpsu serve uses.
//
// Parameters:
//   - ctx: cancellation for connecting.
//   - driver: the database.
//   - source: the SQLite file, or the PostgreSQL connection URI.
//
// Returns:
//   - *Store: the store.
//   - error: [ErrDriver], [ErrNoDatabase], [ErrOlderSchema],
//     [ErrNewerSchema], or a failure to open or connect.
func OpenCurrent(ctx context.Context, driver Driver, source string) (*Store, error) {
	dialect, ok := dialects[driver]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrDriver, driver)
	}

	if driver == DriverSQLite {
		_, err := os.Stat(source)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrNoDatabase, err)
		}
	}

	migrations, err := fs.Sub(migrationFiles, dialect.migrationDir)
	if err != nil {
		return nil, fmt.Errorf("store: %s: migrations: %w", driver, err)
	}

	db, err := dialect.open(ctx, source)
	if err != nil {
		return nil, fmt.Errorf("store: %s: %w", driver, errors.Join(err, closeIfOpen(db)))
	}

	store := &Store{
		db: db, dialect: dialect, migrations: migrations, series: map[seriesRef]seriesEntry{},
		seriesMu: sync.Mutex{}, schema: 0,
	}

	err = store.requireCurrent(ctx)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("store: %s: %w", driver, err), db.Close())
	}

	return store, nil
}

// Close closes the database.
//
// Returns:
//   - error: a failure to close.
func (s *Store) Close() error {
	err := s.db.Close()
	if err != nil {
		return fmt.Errorf("store: close: %w", err)
	}

	return nil
}

// Ping checks that the database answers.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: why it does not answer.
func (s *Store) Ping(ctx context.Context) error {
	err := s.db.PingContext(ctx)
	if err != nil {
		return fmt.Errorf("store: ping: %w", err)
	}

	return nil
}

// Schema returns the schema version the store migrated to. A backup records
// it. A backup of a newer schema is then refused.
//
// Returns:
//   - int: the version.
func (s *Store) Schema() int {
	return s.schema
}

// exec runs a statement written with $1-style placeholders.
//
// Parameters:
//   - ctx: cancellation.
//   - execer: the database or a transaction.
//   - query: the statement.
//   - args: its arguments.
//
// Returns:
//   - error: a failed statement.
func (s *Store) exec(ctx context.Context, execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}, query string, args ...any,
) error {
	_, err := execer.ExecContext(ctx, s.dialect.rebind(query), args...)
	if err != nil {
		return fmt.Errorf("exec: %w", err)
	}

	return nil
}

// inTx runs work in a transaction. It commits when work succeeds and rolls
// back otherwise.
//
// Parameters:
//   - ctx: cancellation. When it ends, the transaction rolls back.
//   - opts: the transaction's isolation and access mode, or nil for the
//     database's defaults.
//   - what: names the work in errors.
//   - work: the work.
//
// Returns:
//   - error: work's error or a failure to commit, prefixed with what. A
//     failed rollback joins it.
func (s *Store) inTx(ctx context.Context, opts *sql.TxOptions, what string, work func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, opts)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}

	err = work(tx)
	if err == nil {
		err = tx.Commit()
	}

	if err == nil {
		return nil
	}

	// A context that ended has rolled the transaction back already. A failed
	// commit ends it too. Rollback then reports only that it is done.
	rollbackErr := tx.Rollback()
	if errors.Is(rollbackErr, sql.ErrTxDone) {
		rollbackErr = nil
	}

	return errors.Join(fmt.Errorf("store: %s: %w", what, err), rollbackErr)
}

// lock takes an advisory lock for the rest of a transaction. It does so only
// where the database needs one.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - key: the lock's key.
//
// Returns:
//   - error: a failure to take the lock.
func (s *Store) lock(ctx context.Context, tx *sql.Tx, key int64) error {
	statement := s.dialect.lock(key)
	if statement == "" {
		return nil
	}

	err := s.exec(ctx, tx, statement)
	if err != nil {
		return fmt.Errorf("lock: %w", err)
	}

	return nil
}

// migrate applies every migration the database has not run. It uses one
// transaction that holds the migration lock.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: a failed migration, or [ErrNewerSchema].
func (s *Store) migrate(ctx context.Context) error {
	migrations, err := loadMigrations(s.migrations)
	if err != nil {
		return err
	}

	return s.inTx(ctx, nil, "migrate", func(tx *sql.Tx) error {
		return s.migrateIn(ctx, tx, migrations)
	})
}

// migrateIn applies the pending migrations within a transaction.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - migrations: every migration's SQL. The first is at index 0.
//
// Returns:
//   - error: a failed statement, or [ErrNewerSchema].
func (s *Store) migrateIn(ctx context.Context, tx *sql.Tx, migrations []string) error {
	err := s.lock(ctx, tx, migrationLockKey)
	if err != nil {
		return err
	}

	err = s.exec(ctx, tx, createMigrations)
	if err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	var version int

	err = tx.QueryRowContext(ctx, "SELECT coalesce(max(version), 0) FROM schema_migrations").Scan(&version)
	if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}

	if version > len(migrations) {
		return fmt.Errorf("%w: version %d, this gpsu knows %d", ErrNewerSchema, version, len(migrations))
	}

	for i := version; i < len(migrations); i++ {
		err = s.exec(ctx, tx, migrations[i])
		if err == nil {
			err = s.exec(ctx, tx, "INSERT INTO schema_migrations (version, applied_ms) VALUES ($1, $2)",
				i+1, time.Now().UnixMilli())
		}

		if err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
	}

	s.schema = len(migrations)

	return nil
}

// requireCurrent checks that the database has this gpsu's schema. It
// records the schema.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: [ErrNoDatabase], [ErrOlderSchema], [ErrNewerSchema], or a
//     failed query.
func (s *Store) requireCurrent(ctx context.Context) error {
	var version int

	err := s.db.QueryRowContext(ctx, "SELECT coalesce(max(version), 0) FROM schema_migrations").Scan(&version)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNoDatabase, err)
	}

	migrations, err := loadMigrations(s.migrations)
	if err != nil {
		return err
	}

	switch {
	case version == 0:
		return ErrNoDatabase
	case version < len(migrations):
		return fmt.Errorf("%w: version %d, this gpsu knows %d", ErrOlderSchema, version, len(migrations))
	case version > len(migrations):
		return fmt.Errorf("%w: version %d, this gpsu knows %d", ErrNewerSchema, version, len(migrations))
	default:
	}

	s.schema = version

	return nil
}

// upgrade runs before when an existing database has migrations to run. It
// then migrates.
//
// Parameters:
//   - ctx: cancellation.
//   - before: runs before an upgrade, or nil.
//
// Returns:
//   - error: a failure in before, a failed migration, or [ErrNewerSchema].
func (s *Store) upgrade(ctx context.Context, before BeforeMigrate) error {
	if before == nil {
		return s.migrate(ctx)
	}

	current, err := s.version(ctx)
	if err != nil {
		return err
	}

	migrations, err := loadMigrations(s.migrations)
	if err != nil {
		return err
	}

	if current == 0 || current >= len(migrations) {
		return s.migrate(ctx)
	}

	s.schema = current

	err = before(ctx, s, Upgrade{From: current, To: len(migrations)})
	if err != nil {
		return fmt.Errorf("before upgrading from schema %d: %w", current, err)
	}

	return s.migrate(ctx)
}

// version reads the schema version the database has. It is 0 for a new one.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - int: the version.
//   - error: a failed query.
func (s *Store) version(ctx context.Context) (int, error) {
	err := s.exec(ctx, s.db, createMigrations)
	if err != nil {
		return 0, fmt.Errorf("create schema_migrations: %w", err)
	}

	var version int

	err = s.db.QueryRowContext(ctx, "SELECT coalesce(max(version), 0) FROM schema_migrations").Scan(&version)
	if err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}

	return version, nil
}

// closeIfOpen closes a database that opened. It cleans up after a later
// failure.
//
// Parameters:
//   - db: the database, or nil.
//
// Returns:
//   - error: a failure to close.
func closeIfOpen(db *sql.DB) error {
	if db == nil {
		return nil
	}

	err := db.Close()
	if err != nil {
		return fmt.Errorf("close: %w", err)
	}

	return nil
}

// openMigrating opens a database and migrates it with the migrations given.
//
// Parameters:
//   - ctx: cancellation for connecting and migrating.
//   - driver: the database. It has a dialect.
//   - source: the SQLite file, or the PostgreSQL connection URI.
//   - before: runs before an upgrade, or nil.
//   - migrations: the database's migration files.
//
// Returns:
//   - *Store: the store.
//   - error: [ErrNewerSchema], a failure in before, or a failure to open,
//     connect, or migrate.
func openMigrating(
	ctx context.Context, driver Driver, source string, before BeforeMigrate, migrations fs.FS,
) (*Store, error) {
	dialect := dialects[driver]

	db, err := dialect.open(ctx, source)
	if err != nil {
		return nil, fmt.Errorf("store: %s: %w", driver, errors.Join(err, closeIfOpen(db)))
	}

	store := &Store{
		db: db, dialect: dialect, migrations: migrations, series: map[seriesRef]seriesEntry{},
		seriesMu: sync.Mutex{}, schema: 0,
	}

	err = store.upgrade(ctx, before)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("store: %s: %w", driver, err), db.Close())
	}

	return store, nil
}

// loadMigrations reads a database's migrations in order. It checks that
// they are numbered from 1 with none missing.
//
// Parameters:
//   - migrations: the database's migration files.
//
// Returns:
//   - []string: the migrations' SQL. The first is at index 0.
//   - error: a misnamed or missing migration.
func loadMigrations(migrations fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(migrations, ".")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}

	slices.Sort(names)

	scripts := make([]string, 0, len(names))

	for i, name := range names {
		number, _, ok := strings.Cut(name, "_")

		parsed, err := strconv.Atoi(number)
		if !ok || err != nil || parsed != i+1 {
			return nil, fmt.Errorf("%w: %s", errMigrationName, name)
		}

		script, err := fs.ReadFile(migrations, name)
		if err != nil {
			return nil, fmt.Errorf("read migration %s: %w", name, err)
		}

		scripts = append(scripts, string(script))
	}

	return scripts, nil
}
