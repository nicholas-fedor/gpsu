// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// everything restores every section.
var everything = Sections{Users: true, Settings: true, Dashboards: true, Tokens: true, Curves: true}

// seed fills a store with two users, a setting, preferences, a dashboard,
// and a token.
//
// Parameters:
//   - t: the test.
//   - store: the store.
func seed(t *testing.T, store *Store) {
	t.Helper()

	now := time.UnixMilli(1_000_000)

	for _, sighting := range []Sighting{
		{Subject: "nick", Name: "Nick", Email: "nick@example.com", GroupRole: "admin"},
		{Subject: "sam", Name: "Sam", Email: "", GroupRole: "viewer"},
	} {
		_, _, err := store.SeeUser(t.Context(), sighting, now)
		require.NoError(t, err)
	}

	require.NoError(t, store.PutSetting(t.Context(), "access", `{"limits":null}`, now, "nick"))
	require.NoError(t, store.PutPreferences(t.Context(), "sam", `{"theme":"dark"}`, now))
	require.NoError(t, store.CreateDashboard(t.Context(), &Dashboard{
		Created: now, Updated: now, ID: "d1", Owner: "sam", Name: "Mine", Layout: `{"widgets":[]}`, Shared: true,
	}))
	require.NoError(t, store.CreateToken(t.Context(), &Token{
		Created: now, Expires: now.Add(time.Hour), LastUsed: time.Time{}, ID: "t1", Subject: "sam", Name: "cron",
		SecretHash: []byte{1, 2, 3},
	}))
}

// TestSnapshot covers reading the state a backup keeps: every user, setting,
// preference, dashboard, and token.
func TestSnapshot(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			seed(t, store)

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			require.Len(t, snapshot.Users, 2)
			assert.Equal(t, "nick", snapshot.Users[0].Subject)
			require.Len(t, snapshot.Settings, 1)
			assert.Equal(t, "nick", snapshot.Settings[0].UpdatedBy)
			require.Len(t, snapshot.Preferences, 1)
			assert.JSONEq(t, `{"theme":"dark"}`, snapshot.Preferences[0].Value)
			require.Len(t, snapshot.Dashboards, 1)
			assert.True(t, snapshot.Dashboards[0].Shared)
			require.Len(t, snapshot.Tokens, 1)
			assert.Equal(t, []byte{1, 2, 3}, snapshot.Tokens[0].SecretHash)
			assert.True(t, snapshot.Tokens[0].LastUsed.IsZero())
		})
	}
}

// TestRestore covers a round trip. Changes made after a snapshot are undone
// in the sections restored. A user added since stays. Sections left out stay
// as they are.
func TestRestore(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			seed(t, store)

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)

			later := time.UnixMilli(2_000_000)
			_, err = store.ChangeUser(t.Context(), "sam", UserChange{RoleOverride: new("operator"), Disabled: new(true)})
			require.NoError(t, err)
			_, _, err = store.SeeUser(t.Context(), Sighting{Subject: "olive", Name: "Olive", GroupRole: "viewer"}, later)
			require.NoError(t, err)
			require.NoError(t, store.PutSetting(t.Context(), "defaults", `{}`, later, "nick"))
			require.NoError(t, store.DeleteDashboard(t.Context(), "d1"))
			require.NoError(t, store.CreateToken(t.Context(), &Token{
				Created: later, Expires: later.Add(time.Hour), ID: "t2", Subject: "olive", Name: "new", SecretHash: []byte{9},
			}))

			require.NoError(t, store.Restore(t.Context(), &snapshot, Sections{Users: true, Dashboards: true}))

			sam, _, err := store.User(t.Context(), "sam")
			require.NoError(t, err)
			assert.Empty(t, sam.RoleOverride, "the role set since is undone")
			assert.False(t, sam.Disabled)

			_, found, err := store.User(t.Context(), "olive")
			require.NoError(t, err)
			assert.True(t, found, "a user added since stays")

			restored, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			assert.Len(t, restored.Dashboards, 1)
			assert.Len(t, restored.Settings, 2, "settings were left out")
			assert.Len(t, restored.Tokens, 2, "tokens were left out, so the new one stays")

			require.NoError(t, store.Restore(t.Context(), &snapshot, everything))

			restored, err = store.Snapshot(t.Context())
			require.NoError(t, err)
			assert.Equal(t, snapshot.Settings, restored.Settings)
			assert.Equal(t, snapshot.Tokens, restored.Tokens)
			assert.Equal(t, snapshot.Preferences, restored.Preferences)
		})
	}
}

// TestRestoreCurves covers curve revisions and states in a backup. A
// snapshot holds them all. Restoring it undoes revisions made since and
// gives the old ones back their IDs, so the states still name them. A new
// revision then gets the next ID. A snapshot of a schema without curves
// leaves them as they are, even when asked to restore them.
func TestRestoreCurves(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			first, second := revisionAt(10), revisionAt(20)

			for _, revision := range []*Revision{&first, &second} {
				require.NoError(t, store.AddRevision(t.Context(), revision))
			}

			state := CurveState{
				Updated: time.UnixMilli(20 * minute), Server: "r730xd", UpdatedBy: "nick", RevisionID: first.ID,
				Pinned: true, Learning: false,
			}
			require.NoError(t, store.SetCurveState(t.Context(), &state))

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			require.NotNil(t, snapshot.Curves)
			assert.Equal(t, []Revision{first, second}, snapshot.Curves.Revisions)
			assert.Equal(t, []CurveState{state}, snapshot.Curves.States)

			since := revisionAt(30)
			require.NoError(t, store.AddRevision(t.Context(), &since))
			require.NoError(t, store.SetCurveState(t.Context(), &CurveState{
				Updated: time.UnixMilli(30 * minute), Server: "r730xd", UpdatedBy: "gpsu", RevisionID: since.ID,
			}))

			old := Snapshot{Curves: nil}
			require.NoError(t, store.Restore(t.Context(), &old, everything))

			kept, err := store.Revisions(t.Context(), "r730xd", 10)
			require.NoError(t, err)
			assert.Len(t, kept, 3, "a backup without curves leaves them")

			require.NoError(t, store.Restore(t.Context(), &snapshot, Sections{Curves: true}))

			restored, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			assert.Equal(t, snapshot.Curves, restored.Curves)

			next := revisionAt(40)
			require.NoError(t, store.AddRevision(t.Context(), &next))
			assert.Greater(t, next.ID, second.ID)
		})
	}
}

// TestSnapshotWithoutCurves covers a snapshot of a schema older than curve
// revisions, such as before an upgrade. It holds no curves.
func TestSnapshotWithoutCurves(t *testing.T) {
	t.Parallel()

	store := storeOf(t, backends[0])
	oneBehind(t, store)
	store.schema = curvesSchema - 1

	snapshot, err := store.Snapshot(t.Context())
	require.NoError(t, err)
	assert.Nil(t, snapshot.Curves)
}

// TestRestoreOwnerless covers dashboards and tokens whose owner does not
// exist. They are left out rather than failing the restore.
func TestRestoreOwnerless(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			seed(t, store)

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)

			snapshot.Dashboards[0].Owner, snapshot.Tokens[0].Subject = "ghost", "ghost"

			require.NoError(t, store.Restore(t.Context(), &snapshot, Sections{Dashboards: true, Tokens: true}))

			restored, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			assert.Empty(t, restored.Dashboards)
			assert.Empty(t, restored.Tokens)
		})
	}
}

// TestRestoreLastAdmin covers a restore that would leave no enabled admin.
// Nothing changes.
func TestRestoreLastAdmin(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			seed(t, store)

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)

			snapshot.Users[0].Disabled = true
			snapshot.Settings = nil

			err = store.Restore(t.Context(), &snapshot, everything)
			require.ErrorIs(t, err, ErrLastAdmin)

			unchanged, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			assert.False(t, unchanged.Users[0].Disabled)
			assert.Len(t, unchanged.Settings, 1, "nothing changed")
		})
	}
}

// TestBackupClosed covers a closed database failing both ways.
func TestBackupClosed(t *testing.T) {
	t.Parallel()

	store := storeOf(t, backends[0])
	require.NoError(t, store.db.Close())

	_, err := store.Snapshot(t.Context())
	require.Error(t, err)
	require.Error(t, store.Restore(t.Context(), &Snapshot{}, everything))
}
