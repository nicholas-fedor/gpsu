// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"

	// The pgx driver registers itself as "pgx".
	_ "github.com/jackc/pgx/v5/stdlib"
	// The pure Go SQLite driver registers itself as "sqlite".
	_ "modernc.org/sqlite"
)

// Driver selects the database a store uses.
type Driver string

// dialect is what differs between the databases. Queries are written once,
// with $1-style placeholders, and rewritten for the database.
type dialect struct {
	// open opens a database from its source.
	open func(ctx context.Context, source string) (*sql.DB, error)

	// rebind rewrites a query's placeholders for the database.
	rebind func(query string) string

	// migrationDir holds the database's numbered migrations.
	migrationDir string

	// lock is a statement that serializes migrations across processes, or
	// "" when the transaction alone does.
	lock string
}

// Drivers.
const (
	// DriverSQLite is a local SQLite database file. It is the default.
	DriverSQLite Driver = "sqlite"

	// DriverPostgres is a remote PostgreSQL database.
	DriverPostgres Driver = "postgres"
)

// Store directory permissions: the owner only, since the audit log names
// users.
const dirMode = 0o700

// Connection pool sizes.
const (
	// sqliteConnections is one, so writes never wait on each other.
	sqliteConnections = 1

	// postgresConnections allows the API's reads beside the writer.
	postgresConnections = 4
)

// migrationLockKey identifies gpsu's migration lock among PostgreSQL advisory
// locks: "gpsu" in ASCII.
const migrationLockKey = 0x67707375

// placeholder matches a $1-style placeholder.
var placeholder = regexp.MustCompile(`\$(\d+)`)

// sqlitePragmas apply to every SQLite connection: wait for a lock rather than
// fail, enforce foreign keys, log ahead, and sync at checkpoints only, which
// the write-ahead log keeps safe.
var sqlitePragmas = []string{
	"busy_timeout(5000)",
	"foreign_keys(1)",
	"journal_mode(WAL)",
	"synchronous(NORMAL)",
}

// dialects are the supported databases.
var dialects = map[Driver]dialect{
	DriverSQLite: {
		open: openSQLite,
		// SQLite numbers its placeholders ?1, ?2, and so on.
		rebind:       func(query string) string { return placeholder.ReplaceAllString(query, "?$1") },
		migrationDir: "migrations/sqlite",
		lock:         "",
	},
	DriverPostgres: {
		open:         openPostgres,
		rebind:       func(query string) string { return query },
		migrationDir: "migrations/postgres",
		lock:         fmt.Sprintf("SELECT pg_advisory_xact_lock(%d)", migrationLockKey),
	},
}

// openSQLite opens a SQLite database file, creating its directory.
//
// Parameters:
//   - ctx: unused, since opening a file does not connect.
//   - file: the database file.
//
// Returns:
//   - *[sql.DB]: the database.
//   - error: a directory that cannot be created.
func openSQLite(_ context.Context, file string) (*sql.DB, error) {
	err := os.MkdirAll(filepath.Dir(file), dirMode)
	if err != nil {
		return nil, fmt.Errorf("create directory: %w", err)
	}

	query := url.Values{"_pragma": sqlitePragmas, "_txlock": {"immediate"}}

	db, err := sql.Open(string(DriverSQLite), file+"?"+query.Encode())
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", file, err)
	}

	db.SetMaxOpenConns(sqliteConnections)

	return db, nil
}

// openPostgres opens a PostgreSQL database and checks that it answers.
//
// Parameters:
//   - ctx: cancellation for the first connection.
//   - uri: the connection URI, with its credentials. It never appears in an
//     error.
//
// Returns:
//   - *[sql.DB]: the database.
//   - error: a URI that does not parse, or a database that does not answer.
func openPostgres(ctx context.Context, uri string) (*sql.DB, error) {
	db, err := sql.Open("pgx", uri)
	if err != nil {
		return nil, fmt.Errorf("open: %w", errURI)
	}

	db.SetMaxOpenConns(postgresConnections)

	err = db.PingContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}

	return db, nil
}
