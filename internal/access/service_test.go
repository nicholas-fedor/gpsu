// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package access

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// logger collects warnings.
type logger struct {
	// warnings receives each warning's message.
	warnings chan string
}

// Debug discards a message.
func (logger) Debug(context.Context, string, ...any) {}

// Info discards a message.
func (logger) Info(context.Context, string, ...any) {}

// Warn records a message.
//
// Parameters:
//   - msg: the message.
func (l logger) Warn(_ context.Context, msg string, _ ...any) {
	l.warnings <- msg
}

// newService returns a service over a new store.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *Service: the service.
//   - *store.Store: its store.
//   - logger: its logger.
func newService(t *testing.T) (*Service, *store.Store, logger) {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	log := logger{warnings: make(chan string, 4)}

	return New(Config{Store: database, Now: func() time.Time { return time.Unix(1000, 0) }, Log: log}),
		database, log
}

// TestSaveAndReset covers an admin's changes. They are saved and apply to the
// next policy. The store and the audit log keep them. A reset undoes them.
func TestSaveAndReset(t *testing.T) {
	t.Parallel()

	service, database, _ := newService(t)

	table, err := service.Table(t.Context())
	require.NoError(t, err)
	assert.False(t, table.Changed)
	assert.Equal(t, DefaultLimits(), table.Limits)
	require.Len(t, table.Policies, 3)

	limits := Limits{DashboardsPerUser: 2, WidgetsPerDashboard: 4, SeriesPerChart: 6}
	require.NoError(t, service.Save(t.Context(), "admin", Settings{
		Roles: map[auth.Role]Override{
			auth.RoleViewer: {Grants: map[Capability]bool{BuildDashboards: true}, LongestRange: RangeWeek},
		},
		Limits: &limits,
	}))

	policy, err := service.Policy(t.Context(), auth.RoleViewer)
	require.NoError(t, err)
	assert.True(t, policy.Can(BuildDashboards))
	assert.Equal(t, RangeWeek, policy.LongestRange)

	got, err := service.Limits(t.Context())
	require.NoError(t, err)
	assert.Equal(t, limits, got)

	reloaded := New(Config{Store: database, Now: time.Now, Log: logger{warnings: make(chan string, 1)}})

	policy, err = reloaded.Policy(t.Context(), auth.RoleViewer)
	require.NoError(t, err)
	assert.True(t, policy.Can(BuildDashboards), "a new service reads what was saved")

	require.NoError(t, service.Reset(t.Context(), "admin"))

	policy, err = service.Policy(t.Context(), auth.RoleViewer)
	require.NoError(t, err)
	assert.Equal(t, DefaultPolicy(auth.RoleViewer), policy)

	got, err = service.Limits(t.Context())
	require.NoError(t, err)
	assert.Equal(t, DefaultLimits(), got)

	_, err = database.Setting(t.Context(), settingName)
	require.ErrorIs(t, err, store.ErrNotFound)

	events, err := database.Events(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, "access-reset", events[0].Action)
	assert.Equal(t, "access-change", events[1].Action)
}

// TestSaveRefuses covers settings an admin may not save. Each refusal wraps
// [ErrInvalid]. It leaves the stored settings as they were.
func TestSaveRefuses(t *testing.T) {
	t.Parallel()

	service, _, _ := newService(t)

	for name, settings := range map[string]Settings{
		"admin role": {Roles: map[auth.Role]Override{
			auth.RoleAdmin: {Grants: map[Capability]bool{SeeConnection: false}},
		}},
		"unknown role": {Roles: map[auth.Role]Override{"guest": {}}},
		"unknown capability": {Roles: map[auth.Role]Override{
			auth.RoleViewer: {Grants: map[Capability]bool{"fly": true}},
		}},
		"fixed capability": {Roles: map[auth.Role]Override{
			auth.RoleOperator: {Grants: map[Capability]bool{HandToIDRAC: false}},
		}},
		"unknown range":       {Roles: map[auth.Role]Override{auth.RoleViewer: {LongestRange: "2w"}}},
		"viewer token access": {Roles: map[auth.Role]Override{auth.RoleViewer: {TokenAccess: TokenRole}}},
		"unknown token access": {Roles: map[auth.Role]Override{
			auth.RoleOperator: {TokenAccess: "write"},
		}},
		"zero limit":      {Limits: &Limits{DashboardsPerUser: 0, WidgetsPerDashboard: 1, SeriesPerChart: 1}},
		"too many series": {Limits: &Limits{DashboardsPerUser: 1, WidgetsPerDashboard: 1, SeriesPerChart: 99}},
	} {
		require.ErrorIs(t, service.Save(t.Context(), "admin", settings), ErrInvalid, name)
	}

	table, err := service.Table(t.Context())
	require.NoError(t, err)
	assert.False(t, table.Changed)
}

// TestInvalidStoredSettings covers settings that no longer decode or
// validate: they are logged and the locked-down defaults apply.
func TestInvalidStoredSettings(t *testing.T) {
	t.Parallel()

	for name, value := range map[string]string{
		"not JSON":    "{",
		"not allowed": `{"roles":{"admin":{"grants":{"seeConnection":false}}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			service, database, log := newService(t)
			require.NoError(t, database.PutSetting(t.Context(), settingName, value, time.Unix(0, 0), "admin"))

			policy, err := service.Policy(t.Context(), auth.RoleAdmin)
			require.NoError(t, err)
			assert.Equal(t, DefaultPolicy(auth.RoleAdmin), policy)
			assert.Equal(t, "Stored access settings are invalid, so the defaults apply", <-log.warnings)
		})
	}
}

// TestMaxLimits covers the bounds of the limits. Every default fits within
// them.
func TestMaxLimits(t *testing.T) {
	t.Parallel()

	bounds, defaults := MaxLimits(), DefaultLimits()
	assert.GreaterOrEqual(t, bounds.DashboardsPerUser, defaults.DashboardsPerUser)
	assert.GreaterOrEqual(t, bounds.WidgetsPerDashboard, defaults.WidgetsPerDashboard)
	assert.GreaterOrEqual(t, bounds.SeriesPerChart, defaults.SeriesPerChart)
	assert.True(t, bounds.valid())
}

// TestForget covers settings changed in the store behind the service. The
// cache keeps the old settings until Forget drops it.
func TestForget(t *testing.T) {
	t.Parallel()

	service, database, _ := newService(t)
	require.NoError(t, service.Save(t.Context(), "nick", Settings{Limits: &Limits{
		DashboardsPerUser: 2, WidgetsPerDashboard: 3, SeriesPerChart: 4,
	}}))
	require.NoError(t, database.DeleteSetting(t.Context(), settingName))

	limits, err := service.Limits(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 2, limits.DashboardsPerUser, "the cache still holds the saved limits")

	service.Forget()

	limits, err = service.Limits(t.Context())
	require.NoError(t, err)
	assert.Equal(t, DefaultLimits(), limits)
}
