// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// Handoff is an iDRAC that hasn't taken its fans back.
type Handoff struct {
	// Address is where gpsu reached the iDRAC.
	Address string

	// Server is the server gpsu ran when it last set the fans.
	Server string

	// GUID is the iDRAC's managed system GUID, or zeros when gpsu doesn't know it.
	GUID ipmi.GUID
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

	const query = "SELECT address, server, guid FROM handoffs ORDER BY address"

	err := readRows(ctx, s.db, query, func(rows *sql.Rows) error {
		var (
			handoff Handoff
			guid    []byte
		)

		err := rows.Scan(&handoff.Address, &handoff.Server, &guid)
		if err != nil {
			return fmt.Errorf("handoff: %w", err)
		}

		copy(handoff.GUID[:], guid)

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
			err = s.exec(ctx, tx, "INSERT INTO handoffs (address, server, guid) VALUES ($1, $2, $3)",
				handoff.Address, handoff.Server, handoff.GUID[:])
			if err != nil {
				return err
			}
		}

		return nil
	})
}
