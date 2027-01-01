// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	// The pgx driver registers itself as "pgx".
	_ "github.com/jackc/pgx/v5/stdlib"
	// The pure Go SQLite driver registers itself as "sqlite".
	"modernc.org/sqlite"
)

// Driver selects the database a store uses.
type Driver string

// breach says how a row broke a constraint of its table.
type breach int

// dialect is what differs between the databases. Queries are written once
// with $1-style placeholders. The dialect rewrites them for its database.
type dialect struct {
	// open opens a database from its source.
	open func(ctx context.Context, source string) (*sql.DB, error)

	// rebind rewrites a query's placeholders for the database.
	rebind func(query string) string

	// lock returns a statement that takes an advisory lock for the rest of
	// the transaction. The lock serializes the transaction across processes.
	// The statement is "" when the transaction alone does that.
	lock func(key int64) string

	// resetIdentity returns a statement that moves a table's ID sequence past
	// its largest ID. It runs after rows were written with their IDs. The
	// statement is "" when the database finds the next ID itself.
	resetIdentity func(table string) string

	// breachOf returns how a failed statement's row broke a constraint.
	breachOf func(err error) breach

	// snapshot holds the options of a read that must see the whole
	// database at one moment, such as a backup's.
	snapshot *sql.TxOptions

	// migrationDir holds the database's numbered migrations.
	migrationDir string
}

// Drivers.
const (
	// DriverSQLite is a local SQLite database file. It is the default.
	DriverSQLite Driver = "sqlite"

	// DriverPostgres is a remote PostgreSQL database.
	DriverPostgres Driver = "postgres"
)

// Ways a row breaks a constraint.
const (
	// breachNone is no error, or one that has another cause.
	breachNone breach = iota

	// breachDuplicate is a value that another row already has.
	breachDuplicate

	// breachOther is any other constraint, such as a missing value or a
	// reference to a row that doesn't exist.
	breachOther
)

// Error codes of a broken constraint. SQLite's are in its "Result and Error
// Codes" page.
const (
	// sqlitePrimaryCode masks the primary result code. It is the lowest 8 bits of
	// an extended one.
	sqlitePrimaryCode = 0xff

	// sqliteConstraint is SQLITE_CONSTRAINT, the primary code of every broken
	// constraint.
	sqliteConstraint = 19

	// sqlitePrimaryKey is SQLITE_CONSTRAINT_PRIMARYKEY, a primary key that
	// another row already has.
	sqlitePrimaryKey = 1555

	// sqliteUnique is SQLITE_CONSTRAINT_UNIQUE, a unique value that another row
	// already has.
	sqliteUnique = 2067

	// postgresConstraintClass starts the code of every broken constraint
	// (PostgreSQL 18, appendix A, class 23).
	postgresConstraintClass = "23"

	// postgresUniqueViolation is the code of a value another row already has
	// (PostgreSQL 18, appendix A).
	postgresUniqueViolation = "23505"
)

// Store directory permissions allow the owner only. The audit log names
// users.
const dirMode = 0o700

// Connection pool sizes.
const (
	// sqliteConnections is one. Writes then never wait on each other.
	sqliteConnections = 1

	// postgresConnections allows the API's reads beside the writer.
	postgresConnections = 4
)

// Advisory lock keys of PostgreSQL transactions that must not run at once.
const (
	// migrationLockKey serializes migrations: "gpsu" in ASCII.
	migrationLockKey int64 = 0x67707375

	// usersLockKey serializes changes to users' roles: "gpsu" "usr" in ASCII.
	usersLockKey int64 = 0x67707375_757372
)

// placeholder matches a $1-style placeholder.
var placeholder = regexp.MustCompile(`\$(\d+)`)

// sqlitePragmas apply to every SQLite connection. A connection waits for a
// lock rather than failing. It enforces foreign keys. It logs ahead and syncs
// at checkpoints only. The write-ahead log keeps that safe. It keeps its
// temporary sorts in memory. A container with a read-only root has no
// directory for them.
var sqlitePragmas = []string{
	"busy_timeout(5000)",
	"foreign_keys(1)",
	"journal_mode(WAL)",
	"synchronous(NORMAL)",
	"temp_store(MEMORY)",
}

// dialects are the supported databases.
var dialects = map[Driver]dialect{
	DriverSQLite: {
		open: openSQLite,
		// SQLite numbers its placeholders ?1, ?2, and so on.
		rebind:       func(query string) string { return placeholder.ReplaceAllString(query, "?$1") },
		migrationDir: "migrations/sqlite",
		// Every SQLite write transaction begins immediate and holds the
		// database's write lock. It then needs no advisory lock.
		lock: func(int64) string { return "" },
		// An INTEGER PRIMARY KEY takes the next ID after the largest.
		resetIdentity: func(string) string { return "" },
		breachOf:      sqliteBreach,
		// A SQLite read transaction in WAL mode sees the database as it was
		// when the transaction began ("Isolation In SQLite").
		snapshot: &sql.TxOptions{Isolation: sql.LevelDefault, ReadOnly: true},
	},
	DriverPostgres: {
		open:         openPostgres,
		rebind:       func(query string) string { return query },
		migrationDir: "migrations/postgres",
		lock:         func(key int64) string { return fmt.Sprintf("SELECT pg_advisory_xact_lock(%d)", key) },
		resetIdentity: func(table string) string {
			return fmt.Sprintf("SELECT setval(pg_get_serial_sequence('%[1]s', 'id'), "+
				"coalesce((SELECT max(id) FROM %[1]s), 0) + 1, false)", table)
		},
		breachOf: postgresBreach,
		// At PostgreSQL's default, READ COMMITTED, each statement sees what
		// committed before it began. REPEATABLE READ keeps the snapshot of the
		// transaction's first statement (PostgreSQL 19, section 13.2).
		snapshot: &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true},
	},
}

// openSQLite opens a SQLite database file. It creates the file's directory.
//
// Parameters:
//   - ctx: unused. Opening a file does not connect.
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
//   - uri: the connection URI and its credentials. It never appears in an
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

// postgresBreach returns how a failed statement's row broke a constraint in
// PostgreSQL.
//
// Parameters:
//   - err: the statement's error, or nil.
//
// Returns:
//   - breach: how the row broke the constraint.
func postgresBreach(err error) breach {
	failed, ok := errors.AsType[*pgconn.PgError](err)

	switch {
	case !ok || !strings.HasPrefix(failed.Code, postgresConstraintClass):
		return breachNone
	case failed.Code == postgresUniqueViolation:
		return breachDuplicate
	default:
		return breachOther
	}
}

// sqliteBreach returns how a failed statement's row broke a constraint in
// SQLite.
//
// Parameters:
//   - err: the statement's error, or nil.
//
// Returns:
//   - breach: how the row broke the constraint.
func sqliteBreach(err error) breach {
	failed, ok := errors.AsType[*sqlite.Error](err)
	if !ok || failed.Code()&sqlitePrimaryCode != sqliteConstraint {
		return breachNone
	}

	switch failed.Code() {
	case sqlitePrimaryKey, sqliteUnique:
		return breachDuplicate
	default:
		return breachOther
	}
}
