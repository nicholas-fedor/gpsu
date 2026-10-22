// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"errors"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/users"
)

// TestRevokeLogin covers ending one login. The page confirms it. A login
// that is not the user's is not found. Any other failure is an error.
func TestRevokeLogin(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleViewer)
	h.users.EXPECT().RevokeLogin(mock.Anything, "viewer", "viewer", "l2").Return(nil).Once()
	h.users.EXPECT().RevokeLogin(mock.Anything, "viewer", "viewer", "l2").Return(users.ErrNotFound).Once()
	h.users.EXPECT().RevokeLogin(mock.Anything, "viewer", "viewer", "l2").Return(errors.New("gone")).Once()

	reply := h.page.Post(t, "/account/logins/l2/revoke", url.Values{})
	require.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/account?done=login", reply.Header.Get("Location"))

	assert.Equal(t, http.StatusNotFound, h.page.Post(t, "/account/logins/l2/revoke", url.Values{}).Status)
	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/account/logins/l2/revoke", url.Values{}).Status)
}

// TestSignOutEverywhere covers ending every login and token. The browser
// lands on the signed-out page. A failure is an error.
func TestSignOutEverywhere(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleViewer)
	h.users.EXPECT().SignOutEverywhere(mock.Anything, "viewer", "viewer").Return(nil).Once()
	h.users.EXPECT().SignOutEverywhere(mock.Anything, "viewer", "viewer").Return(errors.New("gone")).Once()

	reply := h.page.Post(t, "/account/sign-out", url.Values{})
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, "Signed out")

	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/account/sign-out", url.Values{}).Status)
}
