// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package dashboards

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// discard drops log messages.
type discard struct{}

// Debug discards a message.
func (discard) Debug(context.Context, string, ...any) {}

// Info discards a message.
func (discard) Info(context.Context, string, ...any) {}

// Warn discards a message.
func (discard) Warn(context.Context, string, ...any) {}

// fixture is a service over a new store. The store has an admin, an
// operator, and a viewer.
type fixture struct {
	// service is the service.
	service *Service

	// store is its store.
	store *store.Store

	// access decides the roles.
	access *access.Service
}

// newFixture returns a fixture.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *fixture: the fixture.
func newFixture(t *testing.T) *fixture {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	for _, subject := range []string{"admin", "operator", "viewer"} {
		_, _, err = database.SeeUser(t.Context(),
			store.Sighting{Subject: subject, Name: subject, Email: "", GroupRole: subject}, time.Unix(0, 0))
		require.NoError(t, err)
	}

	roles := access.New(access.Config{Store: database, Now: time.Now, Log: discard{}})

	return &fixture{
		service: New(Config{
			Store: database, Access: roles, Now: time.Now, Log: discard{}, Servers: func() []string { return []string{"r730xd"} },
		}),
		store:  database,
		access: roles,
	}
}

// caller returns a user acting with their role's current policy.
//
// Parameters:
//   - t: the test.
//   - role: the user's role. It is also their subject.
//
// Returns:
//   - Caller: the caller.
func (f *fixture) caller(t *testing.T, role auth.Role) Caller {
	t.Helper()

	policy, err := f.access.Policy(t.Context(), role)
	require.NoError(t, err)

	return Caller{Access: policy, Subject: string(role)}
}

// draft returns a draft of one chart.
//
// Parameters:
//   - name: the dashboard's name.
//   - shared: whether to share it.
//
// Returns:
//   - Draft: the draft.
func draft(name string, shared bool) Draft {
	return Draft{Name: name, Layout: Layout{Widgets: []Widget{chart("a")}}, Shared: shared}
}

// TestBuildAndShare covers who may build and share. Viewers start unable to
// build. Operators build private dashboards. By default, only admins share.
func TestBuildAndShare(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	viewer, operator, admin := fix.caller(t, auth.RoleViewer), fix.caller(t, auth.RoleOperator),
		fix.caller(t, auth.RoleAdmin)

	_, err := fix.service.Create(t.Context(), viewer, draft("Mine", false))
	require.ErrorIs(t, err, ErrForbidden)

	_, err = fix.service.Create(t.Context(), operator, draft("Shared", true))
	require.ErrorIs(t, err, ErrForbidden)

	private, err := fix.service.Create(t.Context(), operator, draft("  Mine  ", false))
	require.NoError(t, err)
	assert.Equal(t, "Mine", private.Name)
	assert.True(t, private.Editable)
	assert.Equal(t, "operator", private.Owner)

	fleet, err := fix.service.Create(t.Context(), admin, draft("Fleet", true))
	require.NoError(t, err)

	list, err := fix.service.List(t.Context(), viewer)
	require.NoError(t, err)
	require.Len(t, list, 4, "the shared one, then the built-in ones up to a day")
	assert.Equal(t, fleet.ID, list[0].ID)
	assert.False(t, list[0].Editable, "viewers see shared dashboards read only")

	list, err = fix.service.List(t.Context(), operator)
	require.NoError(t, err)
	require.Len(t, list, 6)
	assert.Equal(t, private.ID, list[0].ID, "their own come first")
	assert.Equal(t, fleet.ID, list[1].ID, "shared ones follow")

	_, err = fix.service.Get(t.Context(), viewer, private.ID)
	require.ErrorIs(t, err, ErrNotFound, "a private dashboard stays private")

	events, err := fix.store.Events(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, "dashboard-share", events[0].Action)
}

// TestUpdateAndDelete covers changing dashboards. Owners change their own.
// Admins change shared ones without taking them over. No one else may change
// them.
func TestUpdateAndDelete(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	viewer, operator, admin := fix.caller(t, auth.RoleViewer), fix.caller(t, auth.RoleOperator),
		fix.caller(t, auth.RoleAdmin)

	private, err := fix.service.Create(t.Context(), operator, draft("Mine", false))
	require.NoError(t, err)

	renamed, err := fix.service.Update(t.Context(), operator, private.ID, draft("Renamed", false))
	require.NoError(t, err)
	assert.Equal(t, "Renamed", renamed.Name)

	_, err = fix.service.Update(t.Context(), operator, private.ID, draft("Renamed", true))
	require.ErrorIs(t, err, ErrForbidden, "operators may not share")

	_, err = fix.service.Update(t.Context(), admin, private.ID, draft("Taken", false))
	require.ErrorIs(t, err, ErrNotFound, "admins do not see private dashboards")

	fleet, err := fix.service.Create(t.Context(), admin, draft("Fleet", true))
	require.NoError(t, err)

	_, err = fix.service.Update(t.Context(), viewer, fleet.ID, draft("Mine now", true))
	require.ErrorIs(t, err, ErrForbidden)

	unshared, err := fix.service.Update(t.Context(), admin, fleet.ID, draft("Fleet", false))
	require.NoError(t, err)
	assert.False(t, unshared.Shared)

	_, err = fix.service.Update(t.Context(), operator, fleet.ID, draft("x", false))
	require.ErrorIs(t, err, ErrNotFound)

	_, err = fix.service.Update(t.Context(), operator, DefaultID, draft("x", false))
	require.ErrorIs(t, err, ErrForbidden)

	_, err = fix.service.Update(t.Context(), operator, private.ID, draft("", false))
	require.ErrorIs(t, err, ErrInvalid)

	require.ErrorIs(t, fix.service.Delete(t.Context(), viewer, private.ID), ErrNotFound)
	require.NoError(t, fix.service.Delete(t.Context(), operator, private.ID))
	require.ErrorIs(t, fix.service.Delete(t.Context(), operator, private.ID), ErrNotFound)
	require.NoError(t, fix.service.Delete(t.Context(), admin, fleet.ID))

	events, err := fix.store.Events(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, "dashboard-unshare", events[0].Action)
}

// TestLimitsAndBuiltIn covers the built-in dashboards. Every role sees one
// per range it may chart. No one may change them. It also covers the limits
// on dashboards and widgets. Admins are not held to them.
func TestLimitsAndBuiltIn(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	operator := fix.caller(t, auth.RoleOperator)

	list, err := fix.service.List(t.Context(), operator)
	require.NoError(t, err)

	names := make([]string, 0, len(list))
	for _, dashboard := range list {
		assert.True(t, BuiltIn(dashboard.ID))
		assert.False(t, dashboard.Editable)

		names = append(names, dashboard.Name)
	}

	assert.Equal(t, []string{"Last hour", "Last 6 hours", "Last 24 hours", "Last 7 days"}, names)

	builtIn, err := fix.service.Get(t.Context(), operator, DefaultID)
	require.NoError(t, err)
	assert.Equal(t, Default([]string{"r730xd"}), builtIn.Layout, "the start dashboard draws the last 24 hours")

	week, err := fix.service.Get(t.Context(), operator, DefaultID+"-7d")
	require.NoError(t, err)
	assert.Equal(t, DefaultOver([]string{"r730xd"}, access.RangeWeek), week.Layout)

	_, err = fix.service.Get(t.Context(), fix.caller(t, auth.RoleViewer), DefaultID+"-7d")
	require.ErrorIs(t, err, ErrNotFound, "a viewer may not chart a week")
	assert.False(t, BuiltIn("fleet"))

	limits := access.Limits{DashboardsPerUser: 1, WidgetsPerDashboard: 1, SeriesPerChart: 1}
	require.NoError(t, fix.access.Save(t.Context(), "admin", access.Settings{Roles: nil, Limits: &limits}))

	wide := draft("Wide", false)
	wide.Layout.Widgets = append(wide.Layout.Widgets, chart("b"))

	_, err = fix.service.Create(t.Context(), operator, wide)
	require.ErrorIs(t, err, ErrInvalid)

	_, err = fix.service.Create(t.Context(), operator, draft("One", false))
	require.NoError(t, err)

	_, err = fix.service.Create(t.Context(), operator, draft("Two", false))
	require.ErrorIs(t, err, ErrTooMany)

	_, err = fix.service.Create(t.Context(), fix.caller(t, auth.RoleAdmin), wide)
	require.NoError(t, err, "admins are not held to the limits")

	empty, err := fix.service.Create(t.Context(), fix.caller(t, auth.RoleAdmin), Draft{Name: "Empty", Layout: Layout{}})
	require.NoError(t, err)
	assert.Empty(t, empty.Layout.Widgets)
	assert.NotNil(t, empty.Layout.Widgets)
}
