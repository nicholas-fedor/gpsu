// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/users/mocks"
)

// newOwnerFixture returns the pages for an admin when a user owns gpsu. Nick
// has a local password. Everyone has one login.
//
// Parameters:
//   - t: the test.
//   - owner: the owner's subject.
//
// Returns:
//   - *fixture: the fixture.
func newOwnerFixture(t *testing.T, owner string) *fixture {
	t.Helper()

	h := &fixture{page: pagetest.New(t, auth.RoleAdmin), users: mocks.NewMockUsers(t), access: mocks.NewMockAccess(t)}

	listed := make([]users.User, 0, len(people))
	for _, person := range people {
		person.Owner = person.Subject == owner
		listed = append(listed, person)

		h.users.EXPECT().Get(mock.Anything, person.Subject).Return(person, nil).Maybe()
		h.users.EXPECT().Logins(mock.Anything, person.Subject).Return([]store.Login{{
			ID: "l1", Kind: store.LoginBrowser, Created: time.Now(), LastSeen: time.Now(),
		}}, nil).Maybe()
		h.users.EXPECT().Tokens(mock.Anything, person.Subject).Return(nil, nil).Maybe()
	}

	h.users.EXPECT().List(mock.Anything).Return(listed, nil).Maybe()
	h.users.EXPECT().Owner(mock.Anything).Return(owner, nil).Maybe()
	h.access.EXPECT().Policy(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, role auth.Role) (access.Policy, error) { return access.DefaultPolicy(role), nil },
	).Maybe()

	local := mocks.NewMockAccounts(t)
	local.EXPECT().Kinds(mock.Anything).Return(map[string]accounts.Kind{"nick": accounts.KindPassword}, nil).Maybe()
	local.EXPECT().Kind(mock.Anything, "nick").Return(accounts.KindPassword, nil).Maybe()
	local.EXPECT().Kind(mock.Anything, mock.Anything).Return(accounts.KindProvider, nil).Maybe()

	New(Deps{
		Frame: h.page.Frame, Users: h.users, Access: h.access, Defaults: choices(t), Live: h.page.Hub,
		Accounts: local, PublicURL: "https://gpsu.example",
	}).Register(h.page.Router())

	return h
}

// TestOwnerPageProtected covers the owner's page as another admin sees it.
// It names the owner. It offers no change to the owner's sign-in. The list
// marks the owner. A refused sign-out or role change says why.
func TestOwnerPageProtected(t *testing.T) {
	t.Parallel()

	h := newOwnerFixture(t, "nick")

	reply := h.page.Get(t, "/users/nick")
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, "Only Nick Fedor can change this account.")

	for _, part := range []string{
		`action="/users/nick/sign-out"`, `/users/nick/logins/l1/revoke`, `action="/users/nick/reset-link"`,
		`action="/users/nick/role"`, `/users/nick?confirm=disable`,
	} {
		assert.NotContains(t, reply.Body, part)
	}

	list := h.page.Get(t, "/users")
	assert.Contains(t, list.Body, ">Owner</span>")

	h.users.EXPECT().SignOutEverywhere(mock.Anything, "admin", "nick").Return(store.ErrOwnerProtected).Once()

	refused := h.page.Post(t, "/users/nick/sign-out", url.Values{})
	assert.Equal(t, http.StatusForbidden, refused.Status)
	assert.Contains(t, refused.Body, "Only the owner can change the owner&#39;s account.")

	h.users.EXPECT().Change(mock.Anything, "admin", "nick", mock.Anything).Return(users.User{}, store.ErrOwner).Once()

	refused = h.page.Post(t, "/users/nick/role", url.Values{"role": {"viewer"}})
	assert.Equal(t, http.StatusConflict, refused.Status)
	assert.Contains(t, refused.Body, "Transfer ownership before you change the owner&#39;s role or disable them.")
}

// TestTransferOwner covers the owner handing ownership to another admin. The
// page offers it for an admin with a local password. A name that does not
// match is refused. A refused hand-over says why. A hand-over confirms it.
func TestTransferOwner(t *testing.T) {
	t.Parallel()

	h := newOwnerFixture(t, "admin")

	reply := h.page.Get(t, "/users/nick")
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, `action="/users/nick/owner"`)

	other := h.page.Get(t, "/users/jordan")
	assert.NotContains(t, other.Body, `action="/users/jordan/owner"`, "an operator cannot own gpsu")

	wrong := h.page.Post(t, "/users/nick/owner", url.Values{"confirm": {"Nick"}})
	assert.Equal(t, http.StatusBadRequest, wrong.Status)
	assert.Contains(t, wrong.Body, "Type their name exactly to confirm.")

	h.users.EXPECT().TransferOwner(mock.Anything, "admin", "nick").Return(store.ErrOwnerTarget).Once()
	h.users.EXPECT().TransferOwner(mock.Anything, "admin", "nick").Return(store.ErrNotOwner).Once()
	h.users.EXPECT().TransferOwner(mock.Anything, "admin", "nick").Return(nil).Once()

	refused := h.page.Post(t, "/users/nick/owner", url.Values{"confirm": {"Nick Fedor"}})
	assert.Equal(t, http.StatusBadRequest, refused.Status)
	assert.Contains(t, refused.Body, "The new owner must be an enabled admin")

	refused = h.page.Post(t, "/users/nick/owner", url.Values{"confirm": {"Nick Fedor"}})
	assert.Equal(t, http.StatusForbidden, refused.Status)
	assert.Contains(t, refused.Body, "Only the owner can transfer ownership.")

	done := h.page.Post(t, "/users/nick/owner", url.Values{"confirm": {"Nick Fedor"}})
	assert.Equal(t, http.StatusSeeOther, done.Status)
	assert.Equal(t, "/users/nick?done=owner", done.Header.Get("Location"))
}
