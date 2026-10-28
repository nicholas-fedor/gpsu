// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/users/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
	usersUI "github.com/nicholas-fedor/gpsu/internal/web/ui/users"
)

// fixture is the Users pages behind a harness. Mocks stand in for what they
// consume.
type fixture struct {
	// page signs requests in and holds the frame.
	page *pagetest.Harness

	// users is the users.
	users *mocks.MockUsers

	// access is what each role may do.
	access *mocks.MockAccess
}

// people are the users the fixture lists. Jordan's role is set in gpsu over
// their groups. Taylor has no role. Morgan is disabled.
var people = []users.User{
	{Subject: "nick", Name: "Nick Fedor", Email: "nick@example.com", Role: auth.RoleAdmin, GroupRole: auth.RoleAdmin},
	{
		Subject: "jordan", Name: "Jordan Lee", Email: "jordan@example.com", Role: auth.RoleOperator,
		GroupRole: auth.RoleViewer, RoleOverride: auth.RoleOperator,
	},
	{Subject: "taylor", Name: "Taylor Diaz", Email: "taylor@example.com"},
	{Subject: "morgan", Name: "Morgan Chen", Role: auth.RoleOperator, GroupRole: auth.RoleOperator, Disabled: true},
}

// choices returns the built-in API token choices.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *mocks.MockDefaults: the choices.
func choices(t *testing.T) *mocks.MockDefaults {
	t.Helper()

	choices := mocks.NewMockDefaults(t)
	choices.EXPECT().Tokens(mock.Anything).Return(defaults.Builtin().Tokens, nil).Maybe()

	return choices
}

// newFixture returns the pages for a caller of a role. Every user has one
// login and no tokens.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *fixture: the fixture.
func newFixture(t *testing.T, role auth.Role) *fixture {
	t.Helper()

	return newFixtureWith(t, role, nil, nil)
}

// newFixtureWith returns the pages for a caller of a role, with local
// accounts and their second factors. Every user has one login and no
// tokens.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//   - local: the local accounts, or nil without them.
//   - seconds: the second factors, or nil without them.
//
// Returns:
//   - *fixture: the fixture.
func newFixtureWith(t *testing.T, role auth.Role, local Accounts, seconds Factors) *fixture {
	t.Helper()

	h := &fixture{page: pagetest.New(t, role), users: mocks.NewMockUsers(t), access: mocks.NewMockAccess(t)}
	h.users.EXPECT().List(mock.Anything).Return(people, nil).Maybe()
	h.users.EXPECT().Owner(mock.Anything).Return("", nil).Maybe()

	for _, person := range people {
		h.users.EXPECT().Get(mock.Anything, person.Subject).Return(person, nil).Maybe()
		h.users.EXPECT().Logins(mock.Anything, person.Subject).Return([]store.Login{{
			ID: "l1", Kind: store.LoginBrowser, Created: time.Now(), LastSeen: time.Now(),
		}}, nil).Maybe()
		h.users.EXPECT().Tokens(mock.Anything, person.Subject).Return(nil, nil).Maybe()
	}

	h.access.EXPECT().Policy(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, role auth.Role) (access.Policy, error) { return access.DefaultPolicy(role), nil },
	).Maybe()

	New(Deps{
		Frame: h.page.Frame, Users: h.users, Access: h.access, Defaults: choices(t), Live: h.page.Hub,
		Accounts: local, Factors: seconds, PublicURL: "https://gpsu.example",
	}).Register(h.page.Router())

	return h
}

// TestList covers the Users page. Every user shows with their role and
// status. The tabs count each role and status among the users the search
// matches. A search and a tab narrow the list. A search keeps the tab shown.
func TestList(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)

	reply := h.page.Get(t, "/users")
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"<title>Users · gpsu</title>", "Nick Fedor", "set in gpsu. Their groups say viewer", "No role", "no mapped group",
		"No access", "Disabled", `href="/users/jordan"`, ">JL<",
	} {
		assert.Contains(t, reply.Body, part)
	}

	assert.Regexp(t, uitest.ShownTab("All", 4), reply.Body)

	for _, label := range []string{"Admins", "Operators", "No access", "Disabled"} {
		assert.Regexp(t, uitest.Tab(label, 1), reply.Body)
	}

	reply = h.page.Get(t, "/users?q=jordan")
	assert.Contains(t, reply.Body, "Jordan Lee")
	assert.NotContains(t, reply.Body, "Taylor Diaz")
	assert.Contains(t, reply.Body, `href="/users?filter=admin&amp;q=jordan"`, "tabs keep the search")
	assert.Regexp(t, uitest.ShownTab("All", 1), reply.Body, "tabs count only the users the search matches")

	reply = h.page.Get(t, "/users?filter=disabled")
	assert.Contains(t, reply.Body, "Morgan Chen")
	assert.NotContains(t, reply.Body, "Nick Fedor</span>")
	assert.Regexp(t, uitest.ShownTab("Disabled", 1), reply.Body)
	assert.Contains(t, reply.Body, `name="filter" value="disabled"`, "a search keeps the tab")

	assert.Contains(t, h.page.Get(t, "/users?q=nobody").Body, "No users match.")
}

// TestListAdminsOnly covers the pages' guard. Only admins reach them.
func TestListAdminsOnly(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleOperator)

	for _, target := range []string{"/users", "/users/jordan"} {
		assert.Equal(t, http.StatusForbidden, h.page.Get(t, target).Status, target)
	}
}

// TestListFailures covers a list that cannot be read. It also covers a user
// whose logins or tokens cannot be.
func TestListFailures(t *testing.T) {
	t.Parallel()

	for name, fail := range map[string]func(h *fixture){
		"users": func(h *fixture) { h.users.EXPECT().List(mock.Anything).Return(nil, errors.New("gone")) },
		"logins": func(h *fixture) {
			h.users.EXPECT().List(mock.Anything).Return(people[:1], nil)
			h.users.EXPECT().Logins(mock.Anything, "nick").Return(nil, errors.New("gone"))
		},
		"tokens": func(h *fixture) {
			h.users.EXPECT().List(mock.Anything).Return(people[:1], nil)
			h.users.EXPECT().Logins(mock.Anything, "nick").Return(nil, nil)
			h.users.EXPECT().Tokens(mock.Anything, "nick").Return(nil, errors.New("gone"))
		},
	} {
		h := &fixture{page: pagetest.New(t, auth.RoleAdmin), users: mocks.NewMockUsers(t), access: mocks.NewMockAccess(t)}
		fail(h)
		New(Deps{Frame: h.page.Frame, Users: h.users, Access: h.access, Defaults: choices(t), Live: h.page.Hub}).Register(h.page.Router())

		assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/users").Status, name)
	}
}

// TestListHelpers covers initials, a user's link, roles, and statuses.
func TestListHelpers(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "AK", initials("Alex Kim"))
	assert.Equal(t, "MJ", initials("mary jane watson"))
	assert.Empty(t, initials(""))

	assert.Equal(t, "/users/a%2Fb", Href("a/b"))

	assert.Equal(t, "nick", nameOf(&users.User{Subject: "nick"}))

	name, tone := roleOf(auth.RoleViewer)
	assert.Equal(t, "Viewer", name)
	assert.Equal(t, ui.ToneNormal, tone)

	status, tone := statusOf(&users.User{Role: auth.RoleViewer}, usersUI.KindProvider)
	assert.Equal(t, "Active", status)
	assert.Equal(t, ui.ToneNormal, tone)

	status, _ = statusOf(&users.User{Role: auth.RoleViewer}, usersUI.KindPending)
	assert.Equal(t, "Setup pending", status)

	assert.Equal(t, "set in gpsu", roleNote(&users.User{RoleOverride: "viewer"}, usersUI.KindPassword))
	assert.Equal(t, "no account", roleNote(&users.User{GroupRole: "admin"}, usersUI.KindNone))
	assert.Equal(t, "set in gpsu", roleNote(&users.User{GroupRole: "admin", RoleOverride: "viewer"}, usersUI.KindNone))
	assert.Equal(t, usersUI.KindProvider, kindIn(map[string]string{}, "web-user"))
	assert.Equal(t, usersUI.KindNone, kindIn(map[string]string{}, "local:gone"))

	assert.Equal(t, "never", seen(time.Time{}, new(users.DefaultPreferences())))
	assert.True(t, shown(&users.User{}, "bogus"), "an unknown tab shows everyone")
}
