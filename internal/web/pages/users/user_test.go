// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"errors"
	"net/http"
	"net/url"
	"testing"

	"github.com/nicholas-fedor/gpsu/internal/util"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/users/mocks"
)

// TestShow covers a user's page. It names the role set in gpsu and what the
// groups give. Each form posts under the user's escaped path. A change just
// made is confirmed. An unknown user is not found.
func TestShow(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.users.EXPECT().Get(mock.Anything, "nobody").Return(users.User{}, users.ErrNotFound)

	reply := h.page.Get(t, "/users/jordan?done=role")
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"<title>Jordan Lee · gpsu</title>", "jordan@example.com", "Groups give Viewer.",
		`<option value="operator" selected>Operator</option>`, `action="/users/jordan/logins/l1/revoke"`,
		"Role saved.", "Their tokens only read.", `href="/users/jordan?confirm=disable"`,
	} {
		assert.Contains(t, reply.Body, part)
	}

	assert.NotContains(t, reply.Body, "alertdialog")
	assert.Equal(t, http.StatusNotFound, h.page.Get(t, "/users/nobody").Status)
	h.users.EXPECT().Get(mock.Anything, "auth0|a/b").Return(users.User{Subject: "auth0|a/b", Name: "Slashed"}, nil)
	h.users.EXPECT().Logins(mock.Anything, "auth0|a/b").Return(nil, nil)
	h.users.EXPECT().Tokens(mock.Anything, "auth0|a/b").Return(nil, nil)

	reply = h.page.Get(t, Href("auth0|a/b"))
	require.Equal(t, http.StatusOK, reply.Status, "a subject with a slash reaches its page")
	assert.Contains(t, reply.Body, `action="/users/auth0%7Ca%2Fb/role"`)
	assert.Contains(t, h.page.Get(t, "/users/morgan").Body, `action="/users/morgan/enable"`)
}

// TestShowConfirm covers the review before disabling a user. It counts what
// stops at once and names the admin. A disabled user gets no review.
func TestShowConfirm(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)

	body := h.page.Get(t, "/users/jordan?confirm=disable").Body
	assert.Contains(t, body, `role="alertdialog"`)
	assert.Contains(t, body, "1 login and 0 API tokens stop working.")
	assert.Contains(t, body, "In the audit log as Sam.")

	assert.NotContains(t, h.page.Get(t, "/users/morgan?confirm=disable").Body, "alertdialog")
}

// TestShowFailures covers each read of a user's page that fails.
func TestShowFailures(t *testing.T) {
	t.Parallel()

	jordan := people[1]

	for name, fail := range map[string]func(h *fixture){
		"user": func(h *fixture) {
			h.users.EXPECT().Get(mock.Anything, "jordan").Return(users.User{}, errors.New("gone"))
		},
		"logins": func(h *fixture) {
			h.users.EXPECT().Get(mock.Anything, "jordan").Return(jordan, nil)
			h.users.EXPECT().Logins(mock.Anything, "jordan").Return(nil, errors.New("gone"))
		},
		"tokens": func(h *fixture) {
			h.users.EXPECT().Get(mock.Anything, "jordan").Return(jordan, nil)
			h.users.EXPECT().Logins(mock.Anything, "jordan").Return(nil, nil)
			h.users.EXPECT().Tokens(mock.Anything, "jordan").Return(nil, errors.New("gone"))
		},
		"access": func(h *fixture) {
			h.users.EXPECT().Get(mock.Anything, "jordan").Return(jordan, nil)
			h.users.EXPECT().Logins(mock.Anything, "jordan").Return(nil, nil)
			h.users.EXPECT().Tokens(mock.Anything, "jordan").Return(nil, nil)
			h.access.EXPECT().Policy(mock.Anything, auth.RoleOperator).Return(access.Policy{}, errors.New("gone"))
		},
	} {
		h := &fixture{page: pagetest.New(t, auth.RoleAdmin), users: mocks.NewMockUsers(t), access: mocks.NewMockAccess(t)}
		fail(h)
		New(Deps{Frame: h.page.Frame, Users: h.users, Access: h.access, Defaults: choices(t), Live: h.page.Hub}).Register(h.page.Router())

		assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/users/jordan").Status, name)
	}
}

// TestTokenChoicesFail covers token choices that cannot be read. A user's
// page is not drawn.
func TestTokenChoicesFail(t *testing.T) {
	t.Parallel()

	h := &fixture{page: pagetest.New(t, auth.RoleAdmin), users: mocks.NewMockUsers(t), access: mocks.NewMockAccess(t)}
	h.users.EXPECT().Get(mock.Anything, "jordan").Return(people[1], nil)
	h.users.EXPECT().Logins(mock.Anything, "jordan").Return(nil, nil)
	h.users.EXPECT().Tokens(mock.Anything, "jordan").Return(nil, nil)
	h.access.EXPECT().Policy(mock.Anything, mock.Anything).Return(access.DefaultPolicy(auth.RoleOperator), nil)

	failing := mocks.NewMockDefaults(t)
	failing.EXPECT().Tokens(mock.Anything).Return(defaults.Tokens{}, errors.New("gone"))
	New(Deps{Frame: h.page.Frame, Users: h.users, Access: h.access, Defaults: failing, Live: h.page.Hub}).
		Register(h.page.Router())

	assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/users/jordan").Status)
}

// TestSetRole covers setting a role in gpsu or handing it back to the
// groups. An unknown role is refused. A change that would leave no enabled
// admin is explained on the page.
func TestSetRole(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	viewer, group := auth.RoleViewer, auth.Role("")
	h.users.EXPECT().Change(mock.Anything, "admin", "jordan", users.Change{Role: &viewer}).Return(users.User{}, nil).Once()
	h.users.EXPECT().Change(mock.Anything, "admin", "jordan", users.Change{Role: &group}).Return(users.User{}, nil).Once()
	h.users.EXPECT().Change(mock.Anything, "admin", "nick", mock.Anything).Return(users.User{}, users.ErrLastAdmin).Once()
	h.users.EXPECT().Change(mock.Anything, "admin", "jordan", mock.Anything).Return(users.User{}, errors.New("gone")).Once()

	reply := h.page.Post(t, "/users/jordan/role", url.Values{"role": {"viewer"}})
	require.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/users/jordan?done=role", reply.Header.Get("Location"))

	assert.Equal(t, http.StatusSeeOther, h.page.Post(t, "/users/jordan/role", url.Values{"role": {""}}).Status)
	unknown := h.page.Post(t, "/users/jordan/role", url.Values{"role": {"owner"}})
	assert.Equal(t, http.StatusBadRequest, unknown.Status)
	assert.Equal(t, "choose a role, or the group role", unknown.Body)

	reply = h.page.Post(t, "/users/nick/role", url.Values{"role": {"viewer"}})
	assert.Equal(t, http.StatusConflict, reply.Status)
	assert.Contains(t, reply.Body, "At least one admin must stay enabled.")

	assert.Equal(t, http.StatusInternalServerError,
		h.page.Post(t, "/users/jordan/role", url.Values{"role": {"viewer"}}).Status)
}

// TestDisable covers disabling a user once their name is typed. A name that
// does not match shows the review again. A disabled user can be enabled.
func TestDisable(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.users.EXPECT().Change(mock.Anything, "admin", "jordan", users.Change{Disabled: new(true)}).
		Return(users.User{}, nil).Once()
	h.users.EXPECT().Change(mock.Anything, "admin", "morgan", users.Change{Disabled: new(false)}).
		Return(users.User{}, nil).Once()
	h.users.EXPECT().Get(mock.Anything, "gone").Return(users.User{}, users.ErrNotFound)

	reply := h.page.Post(t, "/users/jordan/disable", url.Values{"confirm": {"Jordan"}})
	require.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Type their name exactly to confirm.")
	assert.Contains(t, reply.Body, `role="alertdialog"`)

	reply = h.page.Post(t, "/users/jordan/disable", url.Values{"confirm": {" Jordan Lee "}})
	require.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/users/jordan?done=disabled", reply.Header.Get("Location"))

	assert.Equal(t, http.StatusSeeOther, h.page.Post(t, "/users/morgan/enable", url.Values{}).Status)
	assert.Equal(t, http.StatusNotFound, h.page.Post(t, "/users/gone/disable", url.Values{}).Status)
}

// TestRevoke covers ending a user's logins and tokens. Each change goes back
// to their page. A login or token that is not theirs is not found.
func TestRevoke(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.users.EXPECT().SignOutEverywhere(mock.Anything, "admin", "jordan").Return(nil).Once()
	h.users.EXPECT().SignOutEverywhere(mock.Anything, "admin", "jordan").Return(errors.New("gone")).Once()
	h.users.EXPECT().RevokeLogin(mock.Anything, "admin", "jordan", "l1").Return(nil).Once()
	h.users.EXPECT().RevokeLogin(mock.Anything, "admin", "jordan", "l9").Return(users.ErrNotFound).Once()
	h.users.EXPECT().DeleteToken(mock.Anything, "admin", "jordan", "t1").Return(nil).Once()
	h.users.EXPECT().DeleteToken(mock.Anything, "admin", "jordan", "t9").Return(users.ErrNotFound).Once()

	for target, want := range map[string]int{
		"/users/jordan/sign-out": http.StatusSeeOther, "/users/jordan/logins/l1/revoke": http.StatusSeeOther,
		"/users/jordan/logins/l9/revoke": http.StatusNotFound, "/users/jordan/tokens/t1/revoke": http.StatusSeeOther,
		"/users/jordan/tokens/t9/revoke": http.StatusNotFound,
	} {
		assert.Equal(t, want, h.page.Post(t, target, url.Values{}).Status, target)
	}

	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/users/jordan/sign-out", url.Values{}).Status)
}

// TestUserHelpers covers the helpers of a user's page. They count and say
// what disabling does. They also say what a role's tokens may do.
func TestUserHelpers(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "1 login", util.Counted(1, "login"))
	assert.Equal(t, "3 API tokens", util.Counted(3, "API token"))
	assert.Equal(t, "2 logins and 1 API token stop working. Any open live view closes.", effectOf(2, 1))
	assert.Equal(t, "Their tokens act with their role", tokenAccess(access.DefaultPolicy(auth.RoleAdmin)))
	require.ErrorContains(t, userError(errors.New("gone"), "change user"), "change user: gone")
}
