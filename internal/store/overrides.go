// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"fmt"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// ClearOverride deletes a server's override.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server's name.
//
// Returns:
//   - error: a failed statement.
func (s *Store) ClearOverride(ctx context.Context, server string) error {
	err := s.exec(ctx, s.db, "DELETE FROM overrides WHERE server = $1", server)
	if err != nil {
		return fmt.Errorf("store: clear override: %w", err)
	}

	return nil
}

// Overrides returns every override that has not expired. It keys them by
// server.
//
// Parameters:
//   - ctx: cancellation.
//   - now: the current time.
//
// Returns:
//   - map[string]control.Override: the overrides.
//   - error: a failed query.
func (s *Store) Overrides(ctx context.Context, now time.Time) (map[string]control.Override, error) {
	rows, err := s.db.QueryContext(ctx, s.dialect.rebind(
		"SELECT server, kind, percent, expires_ms, actor FROM overrides WHERE expires_ms > $1",
	), now.UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("store: query overrides: %w", err)
	}

	defer rows.Close()

	overrides := make(map[string]control.Override)

	for rows.Next() {
		var (
			server    string
			kind      string
			override  control.Override
			expiresMS int64
		)

		err = rows.Scan(&server, &kind, &override.Percent, &expiresMS, &override.Actor)
		if err != nil {
			return nil, fmt.Errorf("store: read overrides: %w", err)
		}

		override.Kind, override.Expires = control.OverrideKind(kind), time.UnixMilli(expiresMS)
		overrides[server] = override
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: read overrides: %w", err)
	}

	return overrides, nil
}

// SaveOverride stores a server's override. It replaces any the server had.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server's name.
//   - override: the override.
//
// Returns:
//   - error: a failed statement.
func (s *Store) SaveOverride(ctx context.Context, server string, override *control.Override) error {
	err := s.exec(ctx, s.db, `INSERT INTO overrides (server, kind, percent, expires_ms, actor)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (server) DO UPDATE SET kind = excluded.kind, percent = excluded.percent,
			expires_ms = excluded.expires_ms, actor = excluded.actor`,
		server, string(override.Kind), override.Percent, override.Expires.UnixMilli(), override.Actor)
	if err != nil {
		return fmt.Errorf("store: save override: %w", err)
	}

	return nil
}
