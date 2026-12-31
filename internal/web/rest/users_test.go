// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
)

// TestUserRoutes covers managing users. Admins list and read them. Admins
// also change them. Each failure is mapped. Other roles are refused.
func TestUserRoutes(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleAdmin)
	h.users.EXPECT().List(mock.Anything).Return([]users.User{}, nil).Once()
	h.users.EXPECT().Get(mock.Anything, "sam").Return(users.User{Subject: "sam"}, nil).Once()
	h.users.EXPECT().Change(mock.Anything, "admin", "sam", mock.Anything).Return(users.User{}, nil).Once()

	for err := range map[error]bool{users.ErrNotFound: true, users.ErrLastAdmin: true, users.ErrInvalid: true} {
		h.users.EXPECT().Change(mock.Anything, "admin", "sam", mock.Anything).Return(users.User{}, err).Once()
	}

	code, _ := h.do(t, http.MethodGet, "/api/v1/users", "")
	assert.Equal(t, http.StatusOK, code)

	code, _ = h.do(t, http.MethodGet, "/api/v1/users/sam", "")
	assert.Equal(t, http.StatusOK, code)

	code, _ = h.do(t, http.MethodPatch, "/api/v1/users/sam", `{"disabled":true}`)
	assert.Equal(t, http.StatusOK, code)

	seen := map[int]bool{}

	for range 3 {
		code, _ = h.do(t, http.MethodPatch, "/api/v1/users/sam", `{"disabled":true}`)
		seen[code] = true
	}

	assert.Equal(t, map[int]bool{http.StatusNotFound: true, http.StatusConflict: true, http.StatusBadRequest: true}, seen)

	code, _ = h.do(t, http.MethodPatch, "/api/v1/users/sam", `[]`)
	assert.Equal(t, http.StatusBadRequest, code)

	viewer := newHarness(t, auth.RoleViewer)

	for _, target := range []string{"/api/v1/users", "/api/v1/users/sam", "/api/v1/users/sam/logins"} {
		code, _ = viewer.do(t, http.MethodGet, target, "")
		assert.Equal(t, http.StatusForbidden, code, target)
	}

	h.users.EXPECT().List(mock.Anything).Return(nil, errBroken).Once()

	code, _ = h.do(t, http.MethodGet, "/api/v1/users", "")
	assert.Equal(t, http.StatusInternalServerError, code)
}

// TestLoginRoutes covers a user's logins. They are listed with the current one
// marked. They are revoked one at a time or all ended at once.
func TestLoginRoutes(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)
	h.users.EXPECT().Logins(mock.Anything, "viewer").Return([]store.Login{
		{ID: "login", Subject: "viewer", Kind: store.LoginBrowser, Expires: time.Unix(9000, 0)},
		{ID: "other", Subject: "viewer", Kind: store.LoginCLI, Expires: time.Unix(9000, 0)},
	}, nil).Once()
	h.users.EXPECT().RevokeLogin(mock.Anything, "viewer", "viewer", "other").Return(nil).Once()
	h.users.EXPECT().RevokeLogin(mock.Anything, "viewer", "viewer", "gone").Return(users.ErrNotFound).Once()
	h.users.EXPECT().SignOutEverywhere(mock.Anything, "viewer", "viewer").Return(nil).Once()

	code, body := h.do(t, http.MethodGet, "/api/v1/users/me/logins", "")
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `"current":true`)

	code, _ = h.do(t, http.MethodDelete, "/api/v1/users/me/logins/other", "")
	assert.Equal(t, http.StatusNoContent, code)

	code, _ = h.do(t, http.MethodDelete, "/api/v1/users/me/logins/gone", "")
	assert.Equal(t, http.StatusNotFound, code)

	code, _ = h.do(t, http.MethodPost, "/api/v1/users/me/sign-out", "")
	assert.Equal(t, http.StatusNoContent, code)
}

// TestTokenRoutes covers personal tokens. They are created only by a role that
// may. They are then listed and deleted. Bad requests are refused.
func TestTokenRoutes(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)

	code, _ := h.do(t, http.MethodPost, "/api/v1/users/me/tokens", `{"name":"ci","duration":"1h"}`)
	assert.Equal(t, http.StatusForbidden, code, "viewers start without tokens")

	h.caller.Access.Grants[access.CreateTokens] = true
	h.users.EXPECT().CreateToken(mock.Anything, "viewer", "ci", time.Hour).Return(users.Token{}, "secret", nil).Once()
	h.users.EXPECT().CreateToken(mock.Anything, "viewer", "", time.Hour).
		Return(users.Token{}, "", fmt.Errorf("%w: name", users.ErrInvalid)).Once()
	h.users.EXPECT().Tokens(mock.Anything, "viewer").Return([]users.Token{}, nil).Once()
	h.users.EXPECT().DeleteToken(mock.Anything, "viewer", "viewer", "t1").Return(nil).Once()

	code, body := h.do(t, http.MethodPost, "/api/v1/users/me/tokens", `{"name":"ci","duration":"1h"}`)
	assert.Equal(t, http.StatusCreated, code)
	assert.Contains(t, body, `"secret"`)

	code, _ = h.do(t, http.MethodPost, "/api/v1/users/me/tokens", `{"name":"","duration":"1h"}`)
	assert.Equal(t, http.StatusBadRequest, code)

	code, _ = h.do(t, http.MethodPost, "/api/v1/users/me/tokens", `{"name":"ci","duration":"soon"}`)
	assert.Equal(t, http.StatusBadRequest, code)

	code, _ = h.do(t, http.MethodGet, "/api/v1/users/me/tokens", "")
	assert.Equal(t, http.StatusOK, code)

	code, _ = h.do(t, http.MethodDelete, "/api/v1/users/me/tokens/t1", "")
	assert.Equal(t, http.StatusNoContent, code)

	code, _ = h.do(t, http.MethodPost, "/api/v1/users/someone/tokens", `{"name":"ci","duration":"1h"}`)
	assert.Equal(t, http.StatusForbidden, code, "tokens are made only for oneself")
}

// TestPreferenceRoutes covers a user's preferences. The user reads and saves
// them. Bad preferences and failures are answered.
func TestPreferenceRoutes(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)
	h.users.EXPECT().Preferences(mock.Anything, "viewer").Return(users.DefaultPreferences(), nil).Once()
	h.users.EXPECT().Preferences(mock.Anything, "viewer").Return(users.Preferences{}, errBroken).Once()
	h.users.EXPECT().SavePreferences(mock.Anything, "viewer", mock.Anything).Return(nil).Once()
	h.users.EXPECT().SavePreferences(mock.Anything, "viewer", mock.Anything).
		Return(fmt.Errorf("%w: theme", users.ErrInvalid)).Once()
	h.users.EXPECT().SavePreferences(mock.Anything, "viewer", mock.Anything).Return(errBroken).Once()

	code, _ := h.do(t, http.MethodGet, "/api/v1/users/me/preferences", "")
	assert.Equal(t, http.StatusOK, code)

	code, _ = h.do(t, http.MethodGet, "/api/v1/users/me/preferences", "")
	assert.Equal(t, http.StatusInternalServerError, code)

	for _, want := range []int{http.StatusOK, http.StatusBadRequest, http.StatusInternalServerError} {
		code, _ = h.do(t, http.MethodPut, "/api/v1/users/me/preferences", `{"mode":"dark"}`)
		assert.Equal(t, want, code)
	}

	code, _ = h.do(t, http.MethodPut, "/api/v1/users/me/preferences", `[]`)
	assert.Equal(t, http.StatusBadRequest, code)
}

// TestOwnerRoutes covers ownership in the API. The owner hands it over. A
// caller who is not the owner, or a user who may not own gpsu, is refused.
// A change to the owner's account by another admin is refused.
func TestOwnerRoutes(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleAdmin)
	h.users.EXPECT().TransferOwner(mock.Anything, "admin", "sam").Return(nil).Once()
	h.users.EXPECT().TransferOwner(mock.Anything, "admin", "sam").Return(store.ErrNotOwner).Once()
	h.users.EXPECT().TransferOwner(mock.Anything, "admin", "jordan").Return(store.ErrOwnerTarget).Once()
	h.users.EXPECT().SignOutEverywhere(mock.Anything, "admin", "nick").Return(store.ErrOwnerProtected).Once()
	h.users.EXPECT().Change(mock.Anything, "admin", "nick", mock.Anything).Return(users.User{}, store.ErrOwner).Once()

	for _, test := range []struct {
		path string
		want int
	}{
		{"/api/v1/users/sam/owner", http.StatusNoContent},
		{"/api/v1/users/sam/owner", http.StatusForbidden},
		{"/api/v1/users/jordan/owner", http.StatusBadRequest},
		{"/api/v1/users/nick/sign-out", http.StatusForbidden},
	} {
		code, _ := h.do(t, http.MethodPost, test.path, "")
		assert.Equal(t, test.want, code, test.path)
	}

	code, _ := h.do(t, http.MethodPatch, "/api/v1/users/nick", `{"role":"viewer"}`)
	assert.Equal(t, http.StatusConflict, code, "the owner stays an admin")

	code, _ = newHarness(t, auth.RoleOperator).do(t, http.MethodPost, "/api/v1/users/sam/owner", "")
	assert.Equal(t, http.StatusForbidden, code)
}
