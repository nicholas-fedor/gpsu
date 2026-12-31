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

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/factors"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/users/mocks"
)

// newFactorFixture returns the pages for an admin. Jordan has a local
// password and an authenticator app. Taylor has a local password and no
// app, and must add one.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *fixture: the fixture.
//   - *mocks.MockAccounts: the local accounts.
func newFactorFixture(t *testing.T) (*fixture, *mocks.MockAccounts) {
	t.Helper()

	local := mocks.NewMockAccounts(t)
	local.EXPECT().Kinds(mock.Anything).Return(map[string]accounts.Kind{
		"jordan": accounts.KindPassword, "taylor": accounts.KindPassword,
	}, nil).Maybe()
	local.EXPECT().Kind(mock.Anything, "jordan").Return(accounts.KindPassword, nil).Maybe()
	local.EXPECT().Kind(mock.Anything, "taylor").Return(accounts.KindPassword, nil).Maybe()
	local.EXPECT().Kind(mock.Anything, mock.Anything).Return(accounts.KindProvider, nil).Maybe()
	local.EXPECT().RequiresSecondFactor(mock.Anything, "jordan").Return(false, nil).Maybe()
	local.EXPECT().RequiresSecondFactor(mock.Anything, "taylor").Return(true, nil).Maybe()

	seconds := mocks.NewMockFactors(t)
	seconds.EXPECT().Status(mock.Anything, "jordan").Return(factors.Status{
		Added: time.Date(2026, time.October, 21, 8, 40, 0, 0, time.UTC), LastUsed: time.Time{}, RecoveryCodes: 8, App: true,
	}, nil).Maybe()
	seconds.EXPECT().Status(mock.Anything, "taylor").Return(factors.Status{
		Added: time.Time{}, LastUsed: time.Time{}, RecoveryCodes: 0, App: false,
	}, nil).Maybe()

	return newFixtureWith(t, auth.RoleAdmin, local, seconds), local
}

// TestSecondFactorCard covers the card on a user's page. A user with an app
// shows it with a way to remove it. A user without one who must have one
// is told they add one at their next sign-in. A user of the identity
// provider has no card.
func TestSecondFactorCard(t *testing.T) {
	t.Parallel()

	h, _ := newFactorFixture(t)

	body := h.page.Get(t, Href("jordan")).Body
	for _, part := range []string{"Current: Enabled", "8 left", `href="/users/jordan?confirm=remove-factors"`} {
		assert.Contains(t, body, part)
	}

	assert.NotContains(t, body, "alertdialog")

	body = h.page.Get(t, Href("taylor")).Body
	assert.Contains(t, body, "Taylor Diaz adds an authenticator app or a passkey at their next sign-in.")
	assert.NotContains(t, body, "Remove second factors")

	assert.NotContains(t, h.page.Get(t, Href("nick")).Body, "factor-title")
}

// TestRemoveUserFactors covers removing a user's app. The page confirms first
// and says what changes. Removal goes back to the page with a notice. The
// admin's own app and the owner's are refused with the reason.
func TestRemoveUserFactors(t *testing.T) {
	t.Parallel()

	h, local := newFactorFixture(t)

	body := h.page.Get(t, Href("jordan")+"?confirm=remove-factors").Body
	assert.Contains(t, body, "Remove Jordan Lee's second factors?")
	assert.Contains(t, body, "Jordan Lee signs in with a password alone.")
	assert.Contains(t, body, `action="/users/jordan/second-factor/remove"`)

	local.EXPECT().RemoveUserFactors(mock.Anything, "admin", "jordan").Return(nil).Once()

	reply := h.page.Post(t, Href("jordan")+"/second-factor/remove", url.Values{})
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, Href("jordan")+"?done=factors", reply.Header.Get("Location"))
	assert.Contains(t, h.page.Get(t, Href("jordan")+"?done=factors").Body, "Second factors removed.")

	local.EXPECT().RemoveUserFactors(mock.Anything, "admin", "jordan").Return(store.ErrOwnerProtected).Once()

	reply = h.page.Post(t, Href("jordan")+"/second-factor/remove", url.Values{})
	assert.Equal(t, http.StatusForbidden, reply.Status)
	assert.Contains(t, reply.Body, "Only the owner can change the owner&#39;s account.")

	local.EXPECT().RemoveUserFactors(mock.Anything, "admin", "jordan").Return(accounts.ErrOwnFactors).Once()

	reply = h.page.Post(t, Href("jordan")+"/second-factor/remove", url.Values{})
	assert.Equal(t, http.StatusConflict, reply.Status)
	assert.Contains(t, reply.Body, "Remove your own second factors on My account.")
}
