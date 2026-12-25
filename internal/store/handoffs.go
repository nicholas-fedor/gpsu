// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Handoff is an iDRAC that hasn't taken its fans back.
type Handoff struct {
	// Address is where gpsu reached the iDRAC.
	Address string

	// Server is the server gpsu ran there.
	Server string
}

// ClearHandoff deletes the handoff that is due at an address, if any.
//
// Parameters:
//   - ctx: cancellation.
//   - address: the iDRAC's address.
//
// Returns:
//   - error: a failed statement.
func (s *Store) ClearHandoff(ctx context.Context, address string) error {
	err := s.exec(ctx, s.db, "DELETE FROM handoffs WHERE address = $1", address)
	if err != nil {
		return fmt.Errorf("store: clear handoff: %w", err)
	}

	return nil
}

// Handoffs returns every handoff that is due sorted by address.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - []Handoff: the handoffs.
//   - error: a failed query.
func (s *Store) Handoffs(ctx context.Context) ([]Handoff, error) {
	var due []Handoff

	err := readRows(ctx, s.db, "SELECT address, server FROM handoffs ORDER BY address", func(rows *sql.Rows) error {
		var handoff Handoff

		err := rows.Scan(&handoff.Address, &handoff.Server)
		if err != nil {
			return fmt.Errorf("handoff: %w", err)
		}

		due = append(due, handoff)

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: read handoffs: %w", err)
	}

	return due, nil
}

// SaveHandoff keeps a handoff that is due. It replaces any at its address.
//
// Parameters:
//   - ctx: cancellation.
//   - handoff: the handoff.
//
// Returns:
//   - error: a failed statement.
func (s *Store) SaveHandoff(ctx context.Context, handoff Handoff) error {
	err := s.exec(ctx, s.db, `INSERT INTO handoffs (address, server) VALUES ($1, $2)
		ON CONFLICT (address) DO UPDATE SET server = excluded.server`, handoff.Address, handoff.Server)
	if err != nil {
		return fmt.Errorf("store: save handoff: %w", err)
	}

	return nil
}
