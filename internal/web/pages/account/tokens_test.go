// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/account/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
)

// TestCreateToken covers creating a token. A role that may not is refused.
// A new token's secret shows once. A refusal is explained on the page. Any
// other failure is an error.
func TestCreateToken(t *testing.T) {
	t.Parallel()

	viewer := newFixture(t, auth.RoleViewer)
	assert.Equal(t, http.StatusForbidden, viewer.page.Post(t, "/account/tokens", url.Values{"name": {"cron"}}).Status)

	h := newFixture(t, auth.RoleAdmin)
	created := users.Token{ID: "ABC", Name: "cron", Expires: time.Date(2027, time.January, 19, 0, 0, 0, 0, time.UTC)}
	h.users.EXPECT().CreateToken(mock.Anything, "admin", "cron", 90*24*time.Hour).Return(created, "gpsu_ABC_secret", nil).Once()
	h.users.EXPECT().CreateToken(mock.Anything, "admin", "", time.Duration(0)).
		Return(users.Token{}, "", refusal.Newf(users.ErrInvalid, "name must be 1 to 100 characters")).Once()
	h.users.EXPECT().CreateToken(mock.Anything, "admin", "cron", mock.Anything).
		Return(users.Token{}, "", errors.New("gone")).Once()

	reply := h.page.Post(t, "/account/tokens", url.Values{"name": {"cron"}, "lifetime": {"2160h0m0s"}})
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, `value="gpsu_ABC_secret"`)
	assert.Contains(t, reply.Body, "Copy this token now.")
	assert.Contains(t, reply.Body, "2027-01-19")
	assert.Contains(t, reply.Body, "Your role", "an admin's tokens act with the admin role")

	reply = h.page.Post(t, "/account/tokens", url.Values{"name": {""}, "lifetime": {"forever"}})
	require.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "The token was not created. Name must be 1 to 100 characters.")

	assert.Equal(t, http.StatusInternalServerError,
		h.page.Post(t, "/account/tokens", url.Values{"name": {"cron"}, "lifetime": {"168h"}}).Status)
}

// TestRevokeToken covers revoking a token. The page confirms it. A token
// that is not the user's is not found.
func TestRevokeToken(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.users.EXPECT().DeleteToken(mock.Anything, "admin", "admin", "ABC").Return(nil).Once()
	h.users.EXPECT().DeleteToken(mock.Anything, "admin", "admin", "ABC").Return(users.ErrNotFound).Once()

	reply := h.page.Post(t, "/account/tokens/ABC/revoke", url.Values{})
	require.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/account?done=token", reply.Header.Get("Location"))

	assert.Equal(t, http.StatusNotFound, h.page.Post(t, "/account/tokens/ABC/revoke", url.Values{}).Status)
}

// TestTokensCard covers the tokens card. A role that may not create tokens but
// still has some sees them to revoke. It gets no form. A token that ends within
// a week stands out. A role that may create tokens gets the form.
func TestTokensCard(t *testing.T) {
	t.Parallel()

	used := time.Now().Add(-time.Hour)
	tokens := []users.Token{
		{ID: "A", Name: "cron", Expires: time.Now().Add(72 * time.Hour), LastUsed: &used},
		{ID: "B", Name: "ha", Expires: time.Now().Add(60 * 24 * time.Hour)},
	}

	for role, form := range map[auth.Role]bool{auth.RoleOperator: false, auth.RoleAdmin: true} {
		h := &fixture{
			page: pagetest.New(t, role), users: mocks.NewMockUsers(t), boards: mocks.NewMockDashboards(t),
			themes: builtinThemes(t),
		}
		h.users.EXPECT().Get(mock.Anything, string(role)).Return(users.User{Name: "Alex", Role: role}, nil)
		h.users.EXPECT().Logins(mock.Anything, string(role)).Return(nil, nil)
		h.users.EXPECT().Tokens(mock.Anything, string(role)).Return(tokens, nil)
		h.boards.EXPECT().List(mock.Anything, mock.Anything).Return(nil, nil)
		New(Deps{
			Frame: h.page.Frame, Users: h.users, Dashboards: h.boards, Themes: h.themes, Defaults: choices(t),
			Live: h.page.Hub,
		}).Register(h.page.Router())

		body := h.page.Get(t, "/account").Body
		assert.Contains(t, body, "id A", "%+v", role)
		assert.Contains(t, body, `action="/account/tokens/B/revoke"`, "%+v", role)
		assert.Contains(t, body, "text-warn-text", "%+v", role)
		assert.Equal(t, form, strings.Contains(body, `action="/account/tokens"`), "%+v", role)
	}

	assert.Equal(t, "Read only", accessOf(access.DefaultPolicy(auth.RoleOperator)))
	assert.Equal(t, "Same access as your role", accessOf(access.DefaultPolicy(auth.RoleAdmin)))
	assert.Equal(t, "Read only", accessLabel(access.DefaultPolicy(auth.RoleViewer)))
}
