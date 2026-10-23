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
