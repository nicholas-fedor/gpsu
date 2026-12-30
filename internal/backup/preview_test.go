// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/backup/mocks"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// TestPreview covers what a restore would change. Users whose role or state
// goes back are named. Settings that differ are named. Dashboards and tokens
// made since are counted.
func TestPreview(t *testing.T) {
	t.Parallel()

	h := newFixture(t)
	require.NoError(t, h.store.PutSetting(t.Context(), "access", "{}", time.Unix(1, 0), "nick"))

	made, err := h.service.Create(t.Context(), KindManual)
	require.NoError(t, err)

	_, err = h.store.ChangeUser(t.Context(), "sam", store.UserChange{RoleOverride: new("operator"), Disabled: new(true)})
	require.NoError(t, err)
	require.NoError(t, h.store.PutSetting(t.Context(), "access", `{"limits":null}`, time.Unix(2, 0), "nick"))
	require.NoError(t, h.store.CreateToken(t.Context(), &store.Token{
		Created: time.Unix(2, 0), Expires: time.Unix(9_999_999, 0), ID: "t1", Subject: "sam", Name: "new",
		SecretHash: []byte{1},
	}))

	file, err := h.service.Load(made.ID)
	require.NoError(t, err)

	preview, err := h.service.Preview(t.Context(), "nick", &file)
	require.NoError(t, err)
	assert.Equal(t, 2, preview.Users.Count)
	assert.Equal(t, []string{"Sam's role goes from operator to viewer", "Sam is enabled again"}, preview.Users.Changes)
	assert.False(t, preview.Users.LocksOut)
	assert.Equal(t, []string{"access"}, preview.Settings)
	assert.Equal(t, 1, preview.TokensGone)
	assert.Zero(t, preview.DashboardsGone)
	assert.Equal(t, &CurveChanges{Changes: nil, Revisions: 0, Gone: 0, Fresh: true}, preview.Curves)
}

// TestPreviewKeepsOwner covers a preview for an admin who doesn't own gpsu. It
// says the owner's part stays and leaves it out. For the owner, it covers their
// part too. A failed read of the owner is an error.
func TestPreviewKeepsOwner(t *testing.T) {
	t.Parallel()

	now := store.Snapshot{
		Users:    []store.User{{Subject: "nick", Name: "Nick", GroupRole: "admin"}},
		Settings: []store.Setting{{Name: "owner", Value: `{"subject":"nick"}`}},
		Tokens:   []store.Token{{ID: "t1", Subject: "nick"}},
	}
	file := &File{snapshot: store.Snapshot{
		Users:    []store.User{{Subject: "nick", Name: "Nick", GroupRole: "viewer"}},
		Settings: []store.Setting{{Name: "owner", Value: `{"subject":"sam"}`}},
	}}

	database := mocks.NewMockStore(t)
	database.EXPECT().Snapshot(mock.Anything).Return(now, nil)
	database.EXPECT().Owner(mock.Anything).Return("nick", nil).Twice()
	database.EXPECT().Owner(mock.Anything).Return("", errors.New("database gone")).Once()

	service := New(Config{Store: database})

	preview, err := service.Preview(t.Context(), "sam", file)
	require.NoError(t, err)
	assert.True(t, preview.OwnerKept)
	assert.Empty(t, preview.Users.Changes)
	assert.Zero(t, preview.Users.Count)
	assert.Empty(t, preview.Settings)
	assert.Zero(t, preview.TokensGone)

	preview, err = service.Preview(t.Context(), "nick", file)
	require.NoError(t, err)
	assert.False(t, preview.OwnerKept)
	assert.True(t, preview.Users.LocksOut)
	assert.Empty(t, preview.Settings, "ownership never changes")
	assert.Equal(t, 1, preview.TokensGone)

	_, err = service.Preview(t.Context(), "nick", file)
	require.Error(t, err)
}

// TestCurvesPreview covers what restoring the curves would change. A
// backup without curves changes none. Revisions made since are counted.
// Each server whose running revision differs is named. A gpsu without
// revisions is fresh.
func TestCurvesPreview(t *testing.T) {
	t.Parallel()

	assert.Nil(t, curvesPreview(&store.Curves{}, nil))

	backedUp := &store.Curves{
		Revisions: []store.Revision{{ID: 1, Server: "r730xd"}, {ID: 2, Server: "r720"}},
		States: []store.CurveState{
			{Server: "r730xd", RevisionID: 1}, {Server: "r720", RevisionID: 2}, {Server: "same", RevisionID: 0},
		},
	}
	now := &store.Curves{
		Revisions: []store.Revision{{ID: 1, Server: "r730xd"}, {ID: 2, Server: "r720"}, {ID: 3, Server: "r730xd"}},
		States: []store.CurveState{
			{Server: "r730xd", RevisionID: 3}, {Server: "new", RevisionID: 3}, {Server: "same", RevisionID: 0},
		},
	}

	assert.Equal(t, &CurveChanges{
		Changes: []string{
			"new goes back to its template's curve", "r720 runs revision 2", "r730xd runs revision 1",
		},
		Revisions: 2, Gone: 1, Fresh: false,
	}, curvesPreview(now, backedUp))

	assert.True(t, curvesPreview(nil, backedUp).Fresh)
}

// TestServersPreview covers what restoring the servers would change. A
// server added since goes away. One removed since comes back. One whose
// settings or password changed goes back. One alike is not named. A backup
// without servers offers none.
func TestServersPreview(t *testing.T) {
	t.Parallel()

	assert.Nil(t, serversPreview(&store.Inventory{}, nil))

	backedUp := &store.Inventory{Servers: []store.Server{
		{Name: "r720", Settings: "{}"},
		{Name: "r730xd", Settings: `{"passive":true}`},
		{Name: "same", Settings: "{}"},
		{Name: "sealed", Settings: "{}", SealedPassword: []byte{1}},
	}}
	now := &store.Inventory{Servers: []store.Server{
		{Name: "r730xd", Settings: `{"passive":false}`},
		{Name: "r740", Settings: "{}"},
		{Name: "same", Settings: "{}"},
		{Name: "sealed", Settings: "{}", SealedPassword: []byte{2}},
	}}

	assert.Equal(t, &ServerChanges{
		Changes: []string{
			"r720 comes back", "r730xd goes back to its earlier settings", "r740 goes away",
			"sealed goes back to its earlier settings",
		},
		Count: 4, Fresh: false,
	}, serversPreview(now, backedUp))

	assert.True(t, serversPreview(nil, backedUp).Fresh)
}

// TestUsersPreview covers a user who comes back and an admin who would lock
// themselves out.
func TestUsersPreview(t *testing.T) {
	t.Parallel()

	changes := usersPreview(
		[]store.User{{Subject: "nick", Name: "Nick", GroupRole: "admin"}},
		[]store.User{{Subject: "nick", Name: "Nick", GroupRole: "viewer"}, {Subject: "gone", GroupRole: "viewer"}},
		"nick",
	)
	assert.True(t, changes.LocksOut)
	assert.Contains(t, changes.Changes, "gone comes back")
	assert.Equal(t, "no role", roleName(""))
}

// TestSettingsChanged covers settings added, changed, and dropped by a
// restore.
func TestSettingsChanged(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []string{"a", "b", "c"}, settingsChanged(
		[]store.Setting{{Name: "a", Value: "1"}, {Name: "c", Value: "1"}, {Name: "d", Value: "1"}},
		[]store.Setting{{Name: "a", Value: "2"}, {Name: "b", Value: "1"}, {Name: "d", Value: "1"}},
	))
}

// TestThemesChanged covers themes added, changed, renamed, and dropped by a
// restore. A theme the same in both is left out.
func TestThemesChanged(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []string{"theme Added", "theme Changed", "theme Dropped", "theme Renamed"}, themesChanged(
		[]store.Theme{
			{ID: "same", Name: "Same", Document: "1"},
			{ID: "changed", Name: "Changed", Document: "1"},
			{ID: "renamed", Name: "Old", Document: "1"},
			{ID: "dropped", Name: "Dropped", Document: "1"},
		},
		[]store.Theme{
			{ID: "same", Name: "Same", Document: "1"},
			{ID: "changed", Name: "Changed", Document: "2"},
			{ID: "renamed", Name: "Renamed", Document: "1"},
			{ID: "added", Name: "Added", Document: "1"},
		},
	))
}
