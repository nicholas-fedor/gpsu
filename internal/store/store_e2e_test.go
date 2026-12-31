// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build e2e

package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// postgresImage is the PostgreSQL server the e2e store tests run against. It
// is the major version CloudNativePG clusters run.
const postgresImage = "postgres:18.6-alpine@sha256:77f585114c32fbca283dc835b0596f4e52b51b4c6662d7810b2f4084f60a1873"

// postgresPassword is the container's throwaway superuser password.
const postgresPassword = "gpsu-e2e"

// postgresReadyTimeout bounds waiting for the server to accept connections.
const postgresReadyTimeout = time.Minute

// postgresServer is the running container's address. TestMain sets it.
var postgresServer string

// databases numbers the databases created for tests.
var databases atomic.Int64

// TestMain starts a PostgreSQL container and adds it to the backends every
// store test runs against. It removes the container afterwards.
//
// Parameters:
//   - m: the tests.
func TestMain(m *testing.M) {
	ctx, cancel := context.WithTimeout(context.Background(), postgresReadyTimeout)
	container, address, err := startPostgres(ctx)

	cancel()

	if err != nil {
		fmt.Fprintln(os.Stderr, "start PostgreSQL:", err)
		os.Exit(1)
	}

	postgresServer = address
	backends = append(backends, backend{driver: DriverPostgres, source: postgresSource})

	code := m.Run()

	_ = exec.CommandContext(context.Background(), "docker", "rm", "--force", container).Run()

	os.Exit(code)
}

// startPostgres runs the container on a free local port and waits until it
// accepts connections.
//
// Parameters:
//   - ctx: bounds starting and waiting.
//
// Returns:
//   - string: the container ID.
//   - string: the server's host and port.
//   - error: a container that does not start or become ready.
func startPostgres(ctx context.Context) (string, string, error) {
	output, err := exec.CommandContext(ctx, "docker", "run", "--detach", "--rm",
		"--env", "POSTGRES_PASSWORD="+postgresPassword, "--publish", "127.0.0.1::5432", postgresImage).Output()
	if err != nil {
		return "", "", fmt.Errorf("docker run: %w", err)
	}

	container := strings.TrimSpace(string(output))

	output, err = exec.CommandContext(ctx, "docker", "port", container, "5432/tcp").Output()
	if err != nil {
		return container, "", fmt.Errorf("docker port: %w", err)
	}

	address := strings.TrimSpace(strings.Split(string(output), "\n")[0])

	for {
		db, err := sql.Open("pgx", adminURI(address, "postgres"))
		if err == nil {
			err = db.PingContext(ctx)
			_ = db.Close()
		}

		if err == nil {
			return container, address, nil
		}

		select {
		case <-ctx.Done():
			return container, "", fmt.Errorf("not ready: %w", err)
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// postgresSource creates a new, empty database for one test.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - string: the database's URI.
func postgresSource(t *testing.T) string {
	t.Helper()

	name := fmt.Sprintf("test_%d", databases.Add(1))

	admin, err := sql.Open("pgx", adminURI(postgresServer, "postgres"))
	if err != nil {
		t.Fatal(err)
	}

	defer admin.Close()

	_, err = admin.ExecContext(t.Context(), "CREATE DATABASE "+name)
	if err != nil {
		t.Fatal(err)
	}

	return adminURI(postgresServer, name)
}

// adminURI returns the superuser's URI for a database on the server.
//
// Parameters:
//   - address: the server's host and port.
//   - database: the database.
//
// Returns:
//   - string: the URI.
func adminURI(address, database string) string {
	return "postgres://postgres:" + postgresPassword + "@" + address + "/" + database + "?sslmode=disable"
}

// TestMaintainReadsOnlyDue covers how many rows a maintenance pass reads in
// PostgreSQL. It reads the rows it summarizes and the rows it deletes. It
// skips the history between them. That holds for a plan made for the pass and
// for the generic plan PostgreSQL may keep for a repeated statement.
func TestMaintainReadsOnlyDue(t *testing.T) {
	t.Parallel()

	for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()

			store := openStore(t, DriverPostgres, postgresSource(t)+"&plan_cache_mode="+mode)

			// Each connection reports what it read on its own.
			store.db.SetMaxOpenConns(1)

			// Two servers with 10 series each have a sample every 5 s for 330 minutes.
			for _, seed := range []string{
				`INSERT INTO series (server, metric, series_key, label)
				SELECT 'r7' || i % 2, 'metric', 'key' || i, '' FROM generate_series(1, 20) AS i`,
				`INSERT INTO samples (server, time_ms, mode, reason, read_ok, send_ok, sent, passive)
				SELECT 'r7' || server, i * 5000, 'manual', '', true, true, true, false
				FROM generate_series(0, 3959) AS i CROSS JOIN generate_series(0, 1) AS server`,
				`INSERT INTO readings (series_id, time_ms, value)
				SELECT id, i * 5000, 40 FROM generate_series(0, 3959) AS i CROSS JOIN series`,
			} {
				require.NoError(t, store.exec(t.Context(), store.db, seed))
			}

			// The second pass summarizes the last 10 minutes. It deletes the first 10.
			retention := Retention{Raw: 320 * time.Minute, Rollup: 320 * time.Minute}

			require.NoError(t, store.Maintain(t.Context(), time.UnixMilli(320*minute), retention, idle))
			require.NoError(t, store.exec(t.Context(), store.db, "ANALYZE"))

			// The 128 sample summaries are left out. PostgreSQL scans so few at once.
			due := map[string]int{"samples": 2 * 240, "readings": 20 * 240, "reading_rollups": 20 * 2}
			before := map[string]int{}

			for table := range due {
				before[table] = rowsRead(t, store, table)
			}

			require.NoError(t, store.Maintain(t.Context(), time.UnixMilli(330*minute), retention, idle))

			for table, rows := range due {
				read := rowsRead(t, store, table) - before[table]
				assert.GreaterOrEqual(t, read, rows, table)
				assert.Less(t, read, 2*rows, table)
			}
		})
	}
}

// TestOwnerGuardWaits covers each change that an admin makes to a user's
// account while the owner hands gpsu over to that user. It waits for the
// transfer. The new owner is then protected.
func TestOwnerGuardWaits(t *testing.T) {
	t.Parallel()

	now := time.UnixMilli(clockMs + 2_000_000)

	for name, change := range accountChanges(now) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			store := openStore(t, DriverPostgres, postgresSource(t))

			addLocal(t, store, "nick", "admin")
			addLocal(t, store, "sam", "admin")
			require.NoError(t, store.ClaimOwner(t.Context(), "local:nick", now))

			changed := make(chan error, 1)

			require.NoError(t, store.inTx(t.Context(), nil, "transfer", func(tx *sql.Tx) error {
				require.NoError(t, store.lock(t.Context(), tx, usersLockKey))
				require.NoError(t, store.exec(t.Context(), tx, "UPDATE settings SET value = $2 WHERE name = $1",
					ownerSetting, `{"subject":"local:sam"}`))

				go func() { changed <- change(t.Context(), store, "local:alex", "local:sam") }()

				assert.Eventually(t, func() bool {
					var waiting bool

					err := store.db.QueryRowContext(t.Context(), `SELECT EXISTS (SELECT 1 FROM pg_locks
						WHERE locktype = 'advisory' AND NOT granted
						AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))`).Scan(&waiting)

					return err == nil && waiting
				}, 10*time.Second, 10*time.Millisecond, "the change waits for the transfer")

				return nil
			}))

			require.ErrorIs(t, <-changed, ErrOwnerProtected)
		})
	}
}

// rowsRead returns how many of a table's rows a store with one connection has
// read.
//
// Parameters:
//   - t: the test.
//   - store: the store.
//   - table: the table.
//
// Returns:
//   - int: the rows read by scans and through indexes.
func rowsRead(t *testing.T, store *Store, table string) int {
	t.Helper()

	// A connection reports what it read once a second unless told to.
	require.NoError(t, store.exec(t.Context(), store.db, "SELECT pg_stat_force_next_flush()"))

	var rows int

	require.NoError(t, store.db.QueryRowContext(t.Context(), `SELECT seq_tup_read + idx_tup_fetch
		FROM pg_stat_user_tables WHERE relname = $1`, table).Scan(&rows))

	return rows
}
