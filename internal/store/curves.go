// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/curve"
)

// Revision is one version of a server's curve.
type Revision struct {
	// Created is when it was made.
	Created time.Time

	// Server is the server it is for.
	Server string

	// Author is the user who made it, or [ActorDaemon] for a learned one.
	Author string

	// Reason says why it was made.
	Reason string

	// Curve is the curve.
	Curve curve.Curve

	// ID identifies it. Later revisions have larger IDs.
	ID int64
}

// CurveState is which revision a server runs and how its curve may change.
type CurveState struct {
	// Updated is when it last changed, or the zero time for never.
	Updated time.Time

	// Server is the server.
	Server string

	// UpdatedBy is who last changed it, or "".
	UpdatedBy string

	// RevisionID is the revision the server runs, or 0 for the curve in the
	// configuration file.
	RevisionID int64

	// Pinned keeps the curve as it is. Learning proposes no revision.
	Pinned bool

	// Learning lets gpsu propose revisions from the server's readings.
	Learning bool
}

// Curves are every server's curve revisions and states as a backup keeps
// them.
type Curves struct {
	// Revisions are every revision sorted oldest first.
	Revisions []Revision

	// States are every server's state that ever changed.
	States []CurveState
}

// revisionColumns are a revision's columns in the order
// [Store.queryRevisions] reads them.
const revisionColumns = "id, server, created_ms, author, reason, points"

// AddRevision stores a new revision and gives it its ID.
//
// Parameters:
//   - ctx: cancellation.
//   - revision: the revision. Its ID is set.
//
// Returns:
//   - error: a curve that does not encode, or a failed statement.
func (s *Store) AddRevision(ctx context.Context, revision *Revision) error {
	points, err := json.Marshal(revision.Curve)
	if err != nil {
		return fmt.Errorf("store: encode curve: %w", err)
	}

	err = s.db.QueryRowContext(ctx, s.dialect.rebind(`INSERT INTO curve_revisions
		(server, created_ms, author, reason, points) VALUES ($1, $2, $3, $4, $5) RETURNING id`),
		revision.Server, revision.Created.UnixMilli(), revision.Author, revision.Reason, string(points),
	).Scan(&revision.ID)
	if err != nil {
		return fmt.Errorf("store: add revision: %w", err)
	}

	return nil
}

// CurveState returns how a server's curve may change. A server never
// changed runs its configured curve. It is not pinned and not learning.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server.
//
// Returns:
//   - CurveState: the state.
//   - error: a failed query.
func (s *Store) CurveState(ctx context.Context, server string) (CurveState, error) {
	state := CurveState{
		Updated: time.Time{}, Server: server, UpdatedBy: "", RevisionID: 0, Pinned: false, Learning: false,
	}

	var (
		revision  sql.NullInt64
		updatedMS int64
	)

	err := s.db.QueryRowContext(ctx, s.dialect.rebind(`SELECT revision_id, pinned, learning, updated_ms,
		updated_by FROM curve_states WHERE server = $1`), server,
	).Scan(&revision, &state.Pinned, &state.Learning, &updatedMS, &state.UpdatedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return state, nil
	}

	if err != nil {
		return CurveState{}, fmt.Errorf("store: read curve state: %w", err)
	}

	state.RevisionID, state.Updated = revision.Int64, time.UnixMilli(updatedMS)

	return state, nil
}

// Revision returns one revision.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the revision.
//
// Returns:
//   - Revision: the revision.
//   - error: [ErrNotFound], or a failed query.
func (s *Store) Revision(ctx context.Context, id int64) (Revision, error) {
	revisions, err := s.queryRevisions(ctx, "SELECT "+revisionColumns+" FROM curve_revisions WHERE id = $1", id)
	if err != nil {
		return Revision{}, err
	}

	if len(revisions) == 0 {
		return Revision{}, ErrNotFound
	}

	return revisions[0], nil
}

// Revisions returns a server's newest revisions sorted newest first.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server.
//   - limit: the most revisions to return.
//
// Returns:
//   - []Revision: the revisions.
//   - error: a failed query.
func (s *Store) Revisions(ctx context.Context, server string, limit int) ([]Revision, error) {
	return s.queryRevisions(ctx,
		"SELECT "+revisionColumns+" FROM curve_revisions WHERE server = $1 ORDER BY id DESC LIMIT $2", server, limit)
}

// SetCurveState replaces how a server's curve may change.
//
// Parameters:
//   - ctx: cancellation.
//   - state: the state. Its server picks the state it replaces.
//
// Returns:
//   - error: a failed statement such as one naming a revision that does not
//     exist.
func (s *Store) SetCurveState(ctx context.Context, state *CurveState) error {
	revision := sql.NullInt64{Int64: state.RevisionID, Valid: state.RevisionID != 0}

	err := s.exec(ctx, s.db, `INSERT INTO curve_states
		(server, revision_id, pinned, learning, updated_ms, updated_by) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (server) DO UPDATE SET revision_id = excluded.revision_id, pinned = excluded.pinned,
			learning = excluded.learning, updated_ms = excluded.updated_ms, updated_by = excluded.updated_by`,
		state.Server, revision, state.Pinned, state.Learning, state.Updated.UnixMilli(), state.UpdatedBy)
	if err != nil {
		return fmt.Errorf("store: set curve state: %w", err)
	}

	return nil
}

// queryRevisions runs a query of revisions.
//
// Parameters:
//   - ctx: cancellation.
//   - query: a query written with $1-style placeholders. It selects
//     [revisionColumns].
//   - args: the query's arguments.
//
// Returns:
//   - []Revision: the revisions.
//   - error: a failed query, or a stored curve that does not decode.
func (s *Store) queryRevisions(ctx context.Context, query string, args ...any) ([]Revision, error) {
	rows, err := s.db.QueryContext(ctx, s.dialect.rebind(query), args...)
	if err != nil {
		return nil, fmt.Errorf("store: query revisions: %w", err)
	}

	defer rows.Close()

	var revisions []Revision

	for rows.Next() {
		var revision Revision

		revision, err = scanRevision(rows)
		if err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}

		revisions = append(revisions, revision)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: read revisions: %w", err)
	}

	return revisions, nil
}

// scanRevision reads one revision from a row of [revisionColumns].
//
// Parameters:
//   - row: the row.
//
// Returns:
//   - Revision: the revision.
//   - error: a failed read, or a stored curve that does not decode.
func scanRevision(row *sql.Rows) (Revision, error) {
	var (
		revision  Revision
		createdMS int64
		points    string
	)

	err := row.Scan(&revision.ID, &revision.Server, &createdMS, &revision.Author, &revision.Reason, &points)
	if err == nil {
		err = json.Unmarshal([]byte(points), &revision.Curve)
	}

	if err != nil {
		return Revision{}, fmt.Errorf("read revision: %w", err)
	}

	revision.Created = time.UnixMilli(createdMS)

	return revision, nil
}
