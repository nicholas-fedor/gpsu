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

	// Server is the server that uses the iDRAC, or the one gpsu ran there.
	Server string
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

// SaveHandoffs replaces the stored handoffs with those that are due now.
//
// Parameters:
//   - ctx: cancellation.
//   - due: the handoffs. No two share an address.
//
// Returns:
//   - error: a failed statement. The stored handoffs then stay as they were.
func (s *Store) SaveHandoffs(ctx context.Context, due []Handoff) error {
	return s.inTx(ctx, nil, "save handoffs", func(tx *sql.Tx) error {
		err := s.exec(ctx, tx, "DELETE FROM handoffs")
		if err != nil {
			return err
		}

		for _, handoff := range due {
			err = s.exec(ctx, tx, "INSERT INTO handoffs (address, server) VALUES ($1, $2)",
				handoff.Address, handoff.Server)
			if err != nil {
				return err
			}
		}

		return nil
	})
}
