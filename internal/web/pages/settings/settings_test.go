// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/auth"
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
}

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

	h := &fixture{
		page: pagetest.New(t, role), access: mocks.NewMockAccess(t), defaults: mocks.NewMockDefaults(t),
		backups: mocks.NewMockBackups(t), notifications: mocks.NewMockNotifications(t),
	}
	New(Deps{
		Frame: h.page.Frame, Access: h.access, Defaults: h.defaults, Backups: h.backups, Live: h.page.Hub,
		Plan:          Plan{Dir: "/var/lib/gpsu/backups", Hour: 3, Minute: 0, Keep: 14, Scheduled: true},
		Notifications: h.notifications,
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
	assert.True(t, tabsOf("backups")[2].Active)
	assert.True(t, tabsOf("notifications")[3].Active)
}
