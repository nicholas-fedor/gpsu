// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/users/mocks"
)

// newLocalFixture returns the pages for an admin, with local accounts. Jordan
// is a local account made here that waits for setup. The other users sign in
// through the identity provider.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *fixture: the fixture.
//   - *mocks.MockAccounts: the local accounts.
func newLocalFixture(t *testing.T) (*fixture, *mocks.MockAccounts) {
	t.Helper()

	local := mocks.NewMockAccounts(t)
	local.EXPECT().Kinds(mock.Anything).Return(map[string]accounts.Kind{"jordan": accounts.KindPending}, nil).Maybe()
	local.EXPECT().Kind(mock.Anything, "jordan").Return(accounts.KindPending, nil).Maybe()
	local.EXPECT().Kind(mock.Anything, mock.Anything).Return(accounts.KindProvider, nil).Maybe()

	return newFixtureWith(t, auth.RoleAdmin, local, nil), local
}

// TestListLocal covers the list with local accounts. It offers to add one.
// A local account shows its username and waits for setup.
func TestListLocal(t *testing.T) {
	t.Parallel()

	h, _ := newLocalFixture(t)

	reply := h.page.Get(t, "/users")
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		`href="/users?add=1"`, "Add local accounts here.", "local account · jordan", "Setup pending", "set in gpsu",
	} {
		assert.Contains(t, reply.Body, part)
	}

	assert.NotContains(t, reply.Body, "Add a local account", "the dialog waits for the button")

	dialog := h.page.Get(t, "/users?add=1")
	assert.Contains(t, dialog.Body, "Add a local account")
	assert.Contains(t, dialog.Body, `value="viewer" checked`)
}

// TestListWithoutLocal covers the list without local accounts. It offers no
// way to add one, and the add form is not served.
func TestListWithoutLocal(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)

	reply := h.page.Get(t, "/users?add=1")
	assert.NotContains(t, reply.Body, "Add user")
	assert.NotContains(t, reply.Body, "Add a local account")

	posted := h.page.Post(t, "/users", url.Values{"username": {"riley"}})
	assert.Equal(t, http.StatusMethodNotAllowed, posted.Status)
}

// TestAdd covers adding a local account. The admin is the actor. Its setup
// link shows once over the list, built on the public URL.
func TestAdd(t *testing.T) {
	t.Parallel()

	h, local := newLocalFixture(t)
	expires := time.Date(2026, time.October, 24, 14, 5, 0, 0, time.UTC)

	local.EXPECT().Add(mock.Anything, mock.Anything, accounts.NewAccount{
		Username: "riley", Name: "Riley Park", Role: auth.RoleOperator,
	}).Return(accounts.Link{Expires: expires, Secret: "K7Q2"}, nil).Once()

	reply := h.page.Post(t, "/users", url.Values{
		"username": {" riley "}, "name": {"Riley Park"}, "role": {"operator"},
	})
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"Send Riley Park the setup link", `value="https://gpsu.example/auth/setup/K7Q2"`, "Operator", "riley",
		`href="/users"`,
	} {
		assert.Contains(t, reply.Body, part)
	}
}

// TestAddRefused covers an account the service refuses. The form comes back
// with the reason and what was typed.
func TestAddRefused(t *testing.T) {
	t.Parallel()

	h, local := newLocalFixture(t)
	local.EXPECT().Add(mock.Anything, mock.Anything, mock.Anything).Return(accounts.Link{}, accounts.ErrTaken).Once()

	reply := h.page.Post(t, "/users", url.Values{"username": {"nick"}, "name": {""}, "role": {"viewer"}})
	require.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Another user has that username.")
	assert.Contains(t, reply.Body, `name="username" value="nick"`)
}

// TestResetLink covers a reset link from a user's page. It shows once over
// the page. A user whose password is not kept here is refused with a reason.
func TestResetLink(t *testing.T) {
	t.Parallel()

	h, local := newLocalFixture(t)
	local.EXPECT().ResetLink(mock.Anything, mock.Anything, "jordan").
		Return(accounts.Link{Expires: time.Now().Add(time.Hour), Secret: "R3S3T"}, nil).Once()
	local.EXPECT().ResetLink(mock.Anything, mock.Anything, "nick").
		Return(accounts.Link{}, accounts.ErrNotManaged).Once()

	reply := h.page.Post(t, "/users/jordan/reset-link", nil)
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, `value="https://gpsu.example/auth/setup/R3S3T"`)
	assert.Contains(t, reply.Body, `href="/users/jordan"`, "Done goes back to the user's page")

	refused := h.page.Post(t, "/users/nick/reset-link", nil)
	assert.Equal(t, http.StatusBadRequest, refused.Status)
	assert.Contains(t, refused.Body, "password is not set here.")
}

// TestShowLocal covers a local account's page. It offers a reset link, and
// its role form has no group role to go back to.
func TestShowLocal(t *testing.T) {
	t.Parallel()

	h, _ := newLocalFixture(t)

	reply := h.page.Get(t, "/users/jordan")
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, "Local account jordan")
	assert.Contains(t, reply.Body, `action="/users/jordan/reset-link"`)
	assert.NotContains(t, reply.Body, "Use group role")

	refused := h.page.Post(t, "/users/jordan/role", url.Values{"role": {""}})
	assert.Equal(t, http.StatusBadRequest, refused.Status, "a local account keeps a role")
	assert.Equal(t, "choose a role. A local account has no group role", refused.Body)

	h.users.EXPECT().Change(mock.Anything, mock.Anything, "jordan", mock.Anything).
		Return(users.User{}, nil).Once()

	changed := h.page.Post(t, "/users/jordan/role", url.Values{"role": {"admin"}})
	assert.Equal(t, http.StatusSeeOther, changed.Status)
}
