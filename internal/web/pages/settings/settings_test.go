// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/backup"
	"github.com/nicholas-fedor/gpsu/internal/learn"
	"github.com/nicholas-fedor/gpsu/internal/retention"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/theme"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/settings/mocks"
)

// fixture is the Settings pages behind a harness. Mocks stand in for what they
// consume.
type fixture struct {
	// page signs requests in and holds the frame.
	page *pagetest.Harness

	// access is what each role may do.
	access *mocks.MockAccess

	// defaults are the choices forms offer and start with.
	defaults *mocks.MockDefaults

	// backups keeps the backups and restores them.
	backups *mocks.MockBackups

	// notifications keeps the notification targets.
	notifications *mocks.MockNotifications

	// themes keeps the themes in a fresh store.
	themes *theme.Service

	// servers keeps the servers gpsu controls.
	servers *mocks.MockServers

	// dashboards keeps how the site offers dashboards.
	dashboards *mocks.MockDashboards

	// provider keeps the identity provider.
	provider *mocks.MockProvider

	// limits keeps the limits on signing in.
	limits *mocks.MockLimits

	// plans keeps when the daily backup runs and how many backups stay.
	plans *mocks.MockPlans

	// retention keeps how long the history stays.
	retention *mocks.MockRetention

	// learning keeps the learning settings.
	learning *mocks.MockLearning
}

// quietLog drops what a service logs.
type quietLog struct{}

// Warn drops the message.
func (quietLog) Warn(context.Context, string, ...any) {}

// newFixture returns the pages for a caller of a role.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *fixture: the fixture.
func newFixture(t *testing.T, role auth.Role) *fixture {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	h := &fixture{
		page: pagetest.New(t, role), access: mocks.NewMockAccess(t), defaults: mocks.NewMockDefaults(t),
		backups: mocks.NewMockBackups(t), notifications: mocks.NewMockNotifications(t),
		themes:  theme.New(theme.Config{Store: database, Log: quietLog{}, Now: time.Now}),
		servers: mocks.NewMockServers(t), dashboards: mocks.NewMockDashboards(t), provider: mocks.NewMockProvider(t),
		limits: mocks.NewMockLimits(t), plans: mocks.NewMockPlans(t), retention: mocks.NewMockRetention(t),
		learning: mocks.NewMockLearning(t),
	}
	h.limits.EXPECT().Set(mock.Anything).Return(signin.Limits{}, nil).Maybe()
	h.plans.EXPECT().Plan(mock.Anything).Return(backup.DefaultPlan(), nil).Maybe()
	h.backups.EXPECT().Dir().Return("/var/lib/gpsu/backups").Maybe()
	h.retention.EXPECT().Retention(mock.Anything).Return(retention.Default(), nil).Maybe()
	h.learning.EXPECT().Settings(mock.Anything).Return(learn.DefaultSettings(), nil).Maybe()
	New(Deps{
		Frame: h.page.Frame, Access: h.access, Defaults: h.defaults, Backups: h.backups, Live: h.page.Hub,
		Plans: h.plans, Retention: h.retention, Learning: h.learning, Notifications: h.notifications, Themes: h.themes, Servers: h.servers, Dashboards: h.dashboards,
		Provider: h.provider, Limits: h.limits,
	}).Register(h.page.Router())

	return h
}

// TestFirst covers the Settings path and the pages' guard. The path leads to
// the first page.
func TestFirst(t *testing.T) {
	t.Parallel()

	reply := newFixture(t, auth.RoleAdmin).page.Get(t, "/settings")
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/access", reply.Header.Get("Location"))

	operator := newFixture(t, auth.RoleOperator)
	for _, target := range []string{"/settings", "/settings/access", "/settings/defaults", "/settings/backups"} {
		assert.Equal(t, http.StatusForbidden, operator.page.Get(t, target).Status, target)
	}
}

// TestTabsOf covers the tabs with the one shown marked.
func TestTabsOf(t *testing.T) {
	t.Parallel()

	shown := tabsOf("access")
	assert.Equal(t, "/settings/access", shown[0].Href)
	assert.True(t, shown[0].Active)
	assert.False(t, tabsOf("other")[0].Active)
	assert.True(t, tabsOf("sign-in")[1].Active)
	assert.True(t, tabsOf("backups")[3].Active)
	assert.True(t, tabsOf("notifications")[4].Active)
}
