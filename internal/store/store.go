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
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	// The pure Go SQLite driver registers itself as "sqlite".
	_ "modernc.org/sqlite"
)

// Store is an open, migrated database.
type Store struct {
	// db is the database, with one connection so writes never wait on each
	// other.
	db *sql.DB
}

// driverName is the modernc SQLite driver's name.
const driverName = "sqlite"

// migrationDir holds the numbered migrations.
const migrationDir = "migrations"

// Store directory and file permissions: the owner only, since the audit log
// names users.
const (
	dirMode fs.FileMode = 0o700
)

// Store errors.
var (
	// ErrNewerSchema reports a database migrated by a newer gpsu.
	ErrNewerSchema = errors.New("store: database schema is newer than this gpsu")

	// errMigrationName reports a migration file not named NNNN_name.sql.
	errMigrationName = errors.New("migration file name must start with its number")
)

// migrationFiles are the embedded migrations.
//
//go:embed migrations/*.sql
var migrationFiles embed.FS

// connectionPragmas apply to every connection: wait for a lock rather than
// fail, enforce foreign keys, log ahead, and sync at checkpoints only, which
// the write-ahead log keeps safe.
var connectionPragmas = []string{
	"busy_timeout(5000)",
	"foreign_keys(1)",
	"journal_mode(WAL)",
	"synchronous(NORMAL)",
}

// Open opens or creates a database, creating its directory, and migrates it.
//
// Parameters:
//   - ctx: cancellation for opening and migrating.
//   - file: the database file.
//
// Returns:
//   - *Store: the store.
//   - error: a failure to create, open, or migrate, or [ErrNewerSchema].
func Open(ctx context.Context, file string) (*Store, error) {
	err := os.MkdirAll(filepath.Dir(file), dirMode)
	if err != nil {
		return nil, fmt.Errorf("store: create directory: %w", err)
	}

	query := url.Values{"_pragma": connectionPragmas, "_txlock": {"immediate"}}

	db, err := sql.Open(driverName, file+"?"+query.Encode())
	if err != nil {
		return nil, fmt.Errorf("store: open %s: %w", file, err)
	}

	db.SetMaxOpenConns(1)

	store := &Store{db: db}

	err = store.migrate(ctx)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("store: %s: %w", file, err), db.Close())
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

// apply runs one migration and records its number, in one transaction.
//
// Parameters:
//   - ctx: cancellation.
//   - number: the migration's number.
//   - script: the migration's SQL.
//
// Returns:
//   - error: a failed statement.
func (s *Store) apply(ctx context.Context, number int, script string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("migration %d: begin: %w", number, err)
	}

	_, err = tx.ExecContext(ctx, script)
	if err == nil {
		// PRAGMA takes no parameters, and number is an int.
		_, err = tx.ExecContext(ctx, "PRAGMA user_version = "+strconv.Itoa(number))
	}

	if err == nil {
		err = tx.Commit()
	}

	if err != nil {
		return errors.Join(fmt.Errorf("migration %d: %w", number, err), tx.Rollback())
	}

	return nil
}

// migrate applies every migration the database has not run.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: a failed migration, or [ErrNewerSchema].
func (s *Store) migrate(ctx context.Context) error {
	migrations, err := loadMigrations()
	if err != nil {
		return err
	}

	var version int

	err = s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version)
	if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}

	if version > len(migrations) {
		return fmt.Errorf("%w: version %d, this gpsu knows %d", ErrNewerSchema, version, len(migrations))
	}

	for i := version; i < len(migrations); i++ {
		err = s.apply(ctx, i+1, migrations[i])
		if err != nil {
			return err
		}
	}

	return nil
}

// loadMigrations reads the embedded migrations in order, checking that they
// are numbered 1, 2, 3, and so on.
//
// Returns:
//   - []string: the migrations' SQL, the first at index 0.
//   - error: a misnamed or missing migration.
func loadMigrations() ([]string, error) {
	entries, err := migrationFiles.ReadDir(migrationDir)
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

		script, err := migrationFiles.ReadFile(path.Join(migrationDir, name))
		if err != nil {
			return nil, fmt.Errorf("read migration %s: %w", name, err)
		}

		scripts = append(scripts, string(script))
	}

	return scripts, nil
}
