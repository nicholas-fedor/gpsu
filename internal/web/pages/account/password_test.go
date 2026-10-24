// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/account/mocks"
)

// newLocalFixture returns the page for an operator whose sign-in has a kind.
//
// Parameters:
//   - t: the test.
//   - kind: where the operator's sign-in comes from.
//
// Returns:
//   - *fixture: the fixture.
//   - *mocks.MockAccounts: the local accounts.
func newLocalFixture(t *testing.T, kind accounts.Kind) (*fixture, *mocks.MockAccounts) {
	t.Helper()

	local := mocks.NewMockAccounts(t)
	local.EXPECT().Kind(mock.Anything, mock.Anything).Return(kind, nil).Maybe()

	return newFixtureWith(t, auth.RoleOperator, local), local
}

// TestPasswordCard covers the password card. A local account made in the web
// UI gets the form. One from the configuration file is told where its
// password is set. A user of the identity provider gets no card.
func TestPasswordCard(t *testing.T) {
	t.Parallel()

	h, _ := newLocalFixture(t, accounts.KindPassword)
	reply := h.page.Get(t, "/account")
	assert.Contains(t, reply.Body, `action="/account/password"`)
	assert.Contains(t, reply.Body, `autocomplete="current-password"`)

	h, _ = newLocalFixture(t, accounts.KindConfig)
	reply = h.page.Get(t, "/account")
	assert.Contains(t, reply.Body, "Your password is set in the configuration file.")
	assert.NotContains(t, reply.Body, `action="/account/password"`)
	assert.Contains(t, reply.Body, "From the configuration file")

	h, _ = newLocalFixture(t, accounts.KindProvider)
	assert.NotContains(t, h.page.Get(t, "/account").Body, "password-title")
}

// TestChangePassword covers the form. The caller's own login stays signed
// in. A change goes back to the page with a notice. A refusal is explained.
func TestChangePassword(t *testing.T) {
	t.Parallel()

	h, local := newLocalFixture(t, accounts.KindPassword)
	form := url.Values{"current": {"old"}, "password": {"new long enough passphrase"}, "confirm": {"x"}}

	local.EXPECT().ChangePassword(mock.Anything, mock.Anything, mock.Anything, &accounts.Password{
		Current: "old", New: "new long enough passphrase", Confirm: "x",
	}).Return(accounts.ErrMismatch).Once()

	refused := h.page.Post(t, "/account/password", form)
	require.Equal(t, http.StatusBadRequest, refused.Status)
	assert.Contains(t, refused.Body, "New passwords don&#39;t match.")

	local.EXPECT().ChangePassword(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()

	done := h.page.Post(t, "/account/password", form)
	require.Equal(t, http.StatusSeeOther, done.Status)
	assert.Equal(t, "/account?done=password", done.Header.Get("Location"))
	assert.Contains(t, h.page.Get(t, "/account?done=password").Body, "Password changed.")
}

// TestChangePasswordWithoutLocal covers a gpsu without local accounts. The
// form is not served.
func TestChangePasswordWithoutLocal(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleOperator)
	assert.Equal(t, http.StatusNotFound, h.page.Post(t, "/account/password", url.Values{}).Status)
}
