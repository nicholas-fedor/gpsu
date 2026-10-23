// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/curve"
)

// revisionAt returns a revision of r730xd made at a minute. Its curve's first
// point has that minute as its speed.
//
// Parameters:
//   - minutes: when it was made in minutes after the epoch.
//
// Returns:
//   - Revision: the revision.
func revisionAt(minutes int64) Revision {
	return Revision{
		Created: time.UnixMilli(minutes * minute), Server: "r730xd", Author: "nick", Reason: "quieter at idle",
		Curve: curve.Curve{{Temp: 40, Percent: float64(minutes)}, {Temp: 70, Percent: 60}}, ID: 0,
	}
}

// TestRevisions covers storing and reading curve revisions. Each gets a
// larger ID than the one before. A server's revisions come newest first. They
// stop at the limit. They never include another server's. One revision reads
// by its ID. An unknown ID is not found.
func TestRevisions(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			first, second, other := revisionAt(10), revisionAt(20), revisionAt(30)
			other.Server = "r720"

			for _, revision := range []*Revision{&first, &second, &other} {
				require.NoError(t, store.AddRevision(t.Context(), revision))
			}

			assert.Greater(t, second.ID, first.ID)

			newest, err := store.Revisions(t.Context(), "r730xd", 1)
			require.NoError(t, err)
			assert.Equal(t, []Revision{second}, newest)

			all, err := store.Revisions(t.Context(), "r730xd", 10)
			require.NoError(t, err)
			assert.Equal(t, []Revision{second, first}, all)

			read, err := store.Revision(t.Context(), first.ID)
			require.NoError(t, err)
			assert.Equal(t, first, read)

			_, err = store.Revision(t.Context(), other.ID+1)
			require.ErrorIs(t, err, ErrNotFound)
		})
	}
}

// TestCurveStates covers how a server's curve may change. A server never
// changed runs its configured curve. It is unpinned and not learning. A
// state set is read back and replaced as a whole. It may only name a revision
// that exists.
func TestCurveStates(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			state, err := store.CurveState(t.Context(), "r730xd")
			require.NoError(t, err)
			assert.Equal(t, CurveState{Server: "r730xd"}, state)

			revision := revisionAt(10)
			require.NoError(t, store.AddRevision(t.Context(), &revision))

			pinned := CurveState{
				Updated: time.UnixMilli(20 * minute), Server: "r730xd", UpdatedBy: "nick", RevisionID: revision.ID,
				Pinned: true, Learning: false,
			}
			require.NoError(t, store.SetCurveState(t.Context(), &pinned))

			state, err = store.CurveState(t.Context(), "r730xd")
			require.NoError(t, err)
			assert.Equal(t, pinned, state)

			configured := CurveState{
				Updated: time.UnixMilli(30 * minute), Server: "r730xd", UpdatedBy: "olive", RevisionID: 0,
				Pinned: false, Learning: true,
			}
			require.NoError(t, store.SetCurveState(t.Context(), &configured))

			state, err = store.CurveState(t.Context(), "r730xd")
			require.NoError(t, err)
			assert.Equal(t, configured, state)

			missing := configured
			missing.RevisionID = revision.ID + 1
			require.Error(t, store.SetCurveState(t.Context(), &missing))
		})
	}
}

// TestCurvesFail covers a stored curve that does not decode and a database
// that is gone.
func TestCurvesFail(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			require.NoError(t, store.exec(t.Context(), store.db, `INSERT INTO curve_revisions
				(server, created_ms, author, reason, points) VALUES ('r730xd', 0, 'nick', 'x', '{')`))

			_, err := store.Revisions(t.Context(), "r730xd", 1)
			require.Error(t, err)

			require.NoError(t, store.db.Close())

			revision := revisionAt(10)
			require.Error(t, store.AddRevision(t.Context(), &revision))

			_, err = store.CurveState(t.Context(), "r730xd")
			require.Error(t, err)

			_, err = store.Revisions(t.Context(), "r730xd", 1)
			require.Error(t, err)

			require.Error(t, store.SetCurveState(t.Context(), &CurveState{Server: "r730xd"}))
		})
	}
}
