// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Server is a server gpsu controls as the store keeps it. Its password is
// sealed or named in Vault. The store never holds it in the clear.
type Server struct {
	// Created is when it was added.
	Created time.Time

	// Updated is when it last changed.
	Updated time.Time

	// Name names it for its whole life.
	Name string

	// Settings are its connection and control settings as JSON. They never
	// hold a password.
	Settings string

	// KeyID names the key its password is sealed under, or is "" for a
	// password in Vault.
	KeyID string

	// CreatedBy is who added it.
	CreatedBy string

	// UpdatedBy is who last changed it.
	UpdatedBy string

	// SealedPassword is its sealed password, or nil for a password in Vault.
	SealedPassword []byte
}

// Inventory is every server as a backup keeps it. Each password stays sealed
// under the key it was sealed with.
type Inventory struct {
	// Servers are the servers sorted by name.
	Servers []Server
}

// serverColumns are the columns of the servers table in the order the
// queries read them.
const serverColumns = `name, settings, key_id, sealed_password, created_ms, created_by, updated_ms, updated_by`

// ErrServerExists reports a server whose name another server has.
var ErrServerExists = errors.New("store: a server with that name exists")

// CreateServer adds a server.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server.
//
// Returns:
//   - error: [ErrServerExists], or a failed statement.
func (s *Store) CreateServer(ctx context.Context, server *Server) error {
	result, err := s.db.ExecContext(ctx, s.dialect.rebind(`INSERT INTO servers (`+serverColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (name) DO NOTHING`),
		server.Name, server.Settings, server.KeyID, server.SealedPassword, server.Created.UnixMilli(),
		server.CreatedBy, server.Updated.UnixMilli(), server.UpdatedBy)
	if err != nil {
		return fmt.Errorf("store: create server: %w", err)
	}

	added, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: create server: %w", err)
	}

	if added == 0 {
		return ErrServerExists
	}

	return nil
}

// DeleteServer removes a server. Its readings stay until they age out. Its
// curve revisions and its override stay in the database.
//
// Parameters:
//   - ctx: cancellation.
//   - name: the server's name.
//
// Returns:
//   - error: [ErrNotFound], or a failed statement.
func (s *Store) DeleteServer(ctx context.Context, name string) error {
	result, err := s.db.ExecContext(ctx, s.dialect.rebind("DELETE FROM servers WHERE name = $1"), name)
	if err != nil {
		return fmt.Errorf("store: delete server: %w", err)
	}

	return affected(result)
}

// Server returns one server.
//
// Parameters:
//   - ctx: cancellation.
//   - name: the server's name.
//
// Returns:
//   - Server: the server.
//   - error: [ErrNotFound], or a failed query.
func (s *Store) Server(ctx context.Context, name string) (Server, error) {
	row := s.db.QueryRowContext(ctx, s.dialect.rebind(`SELECT `+serverColumns+` FROM servers WHERE name = $1`), name)

	server, err := scanServer(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Server{}, ErrNotFound
	}

	if err != nil {
		return Server{}, fmt.Errorf("store: read server: %w", err)
	}

	return server, nil
}

// Servers returns every server sorted by name.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - []Server: the servers.
//   - error: a failed query.
func (s *Store) Servers(ctx context.Context) ([]Server, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+serverColumns+` FROM servers ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("store: query servers: %w", err)
	}

	defer rows.Close()

	var servers []Server

	for rows.Next() {
		server, scanErr := scanServer(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: read server: %w", scanErr)
		}

		servers = append(servers, server)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: read servers: %w", err)
	}

	return servers, nil
}

// UpdateServer replaces a server's settings and password. Its name and when
// it was added stay.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server with its new settings.
//
// Returns:
//   - error: [ErrNotFound], or a failed statement.
func (s *Store) UpdateServer(ctx context.Context, server *Server) error {
	result, err := s.db.ExecContext(ctx, s.dialect.rebind(`UPDATE servers SET settings = $2, key_id = $3,
		sealed_password = $4, updated_ms = $5, updated_by = $6 WHERE name = $1`),
		server.Name, server.Settings, server.KeyID, server.SealedPassword, server.Updated.UnixMilli(),
		server.UpdatedBy)
	if err != nil {
		return fmt.Errorf("store: update server: %w", err)
	}

	return affected(result)
}

// scanServer reads one server from a row.
//
// Parameters:
//   - row: the row.
//
// Returns:
//   - Server: the server.
//   - error: a failed read.
func scanServer(row interface{ Scan(dest ...any) error }) (Server, error) {
	var (
		server               Server
		createdMS, updatedMS int64
	)

	err := row.Scan(&server.Name, &server.Settings, &server.KeyID, &server.SealedPassword, &createdMS,
		&server.CreatedBy, &updatedMS, &server.UpdatedBy)
	if err != nil {
		return Server{}, err //nolint:wrapcheck // The callers wrap it and tell sql.ErrNoRows apart.
	}

	server.Created, server.Updated = time.UnixMilli(createdMS), time.UnixMilli(updatedMS)

	return server, nil
}
