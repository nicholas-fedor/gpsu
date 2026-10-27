// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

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
	"github.com/nicholas-fedor/gpsu/internal/factors"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/account/mocks"
)

// newFactorFixture returns the page for an operator with a local password.
// Their authenticator app is added or not. They have no passkey.
//
// Parameters:
//   - t: the test.
//   - app: whether the operator has an app.
//
// Returns:
//   - *fixture: the fixture.
//   - *mocks.MockAccounts: the local accounts.
//   - *mocks.MockFactors: the second factors.
func newFactorFixture(t *testing.T, app bool) (*fixture, *mocks.MockAccounts, *mocks.MockFactors) {
	t.Helper()

	return newPasskeyFixture(t, app, nil)
}

// newPasskeyFixture returns the page for an operator with a local password,
// an app or none, and passkeys.
//
// Parameters:
//   - t: the test.
//   - app: whether the operator has an app.
//   - passkeys: the operator's passkeys.
//
// Returns:
//   - *fixture: the fixture.
//   - *mocks.MockAccounts: the local accounts.
//   - *mocks.MockFactors: the second factors.
func newPasskeyFixture(
	t *testing.T, app bool, passkeys []factors.Passkey,
) (*fixture, *mocks.MockAccounts, *mocks.MockFactors) {
	t.Helper()

	local := mocks.NewMockAccounts(t)
	local.EXPECT().Kind(mock.Anything, mock.Anything).Return(accounts.KindPassword, nil).Maybe()

	added := time.Date(2026, time.October, 21, 8, 40, 0, 0, time.UTC)
	status := factors.Status{
		Added: time.Time{}, LastUsed: time.Time{}, RecoveryCodes: 0, Passkeys: len(passkeys), App: false,
	}

	if app {
		status.Added, status.RecoveryCodes, status.App = added, 8, true
	}

	seconds := mocks.NewMockFactors(t)
	seconds.EXPECT().Status(mock.Anything, "operator").Return(status, nil).Maybe()
	seconds.EXPECT().Passkeys(mock.Anything, "operator").Return(passkeys, nil).Maybe()
	seconds.EXPECT().Available().Return(true).Maybe()
	seconds.EXPECT().PasskeysAvailable().Return(true).Maybe()

	return newFixtureWith(t, auth.RoleOperator, local, seconds), local, seconds
}

// TestSecondFactorCard covers the card. Without an app it offers to add
// one. With one it shows when it was added and the codes left. A user of
// the identity provider gets no card.
func TestSecondFactorCard(t *testing.T) {
	t.Parallel()

	h, _, _ := newFactorFixture(t, false)
	body := h.page.Get(t, "/account").Body
	assert.Contains(t, body, "Current: Disabled")
	assert.Contains(t, body, `href="/account?dialog=add-app"`)

	h, _, _ = newFactorFixture(t, true)
	body = h.page.Get(t, "/account").Body

	for _, part := range []string{
		"Current: Enabled", "added 10-21", "never", "8 left", `href="/account?dialog=new-codes"`,
		`href="/account?dialog=remove-app"`,
	} {
		assert.Contains(t, body, part)
	}

	assert.NotContains(t, newFixture(t, auth.RoleOperator).page.Get(t, "/account").Body, "factor-title")
}

// TestAddAppDialog covers adding an app from My account. The dialog shows
// the key. A wrong password or code draws it again with the reason. The
// right ones show the recovery codes once.
func TestAddAppDialog(t *testing.T) {
	t.Parallel()

	h, local, seconds := newFactorFixture(t, false)
	seconds.EXPECT().Begin(mock.Anything, "operator", "operator").Return(factors.Enrollment{
		Secret: "JBSWY3DPEHPK3PXP", URI: "otpauth://totp/gpsu:operator?secret=JBSWY3DPEHPK3PXP",
	}, nil)

	reply := h.page.Get(t, "/account?dialog=add-app")
	assert.Equal(t, "no-store", reply.Header.Get("Cache-Control"))

	for _, part := range []string{`role="dialog"`, "JBSW Y3DP EHPK 3PXP", `action="/account/second-factor"`} {
		assert.Contains(t, reply.Body, part)
	}

	local.EXPECT().AddApp(mock.Anything, "operator", secret.Secret("wrong"), "123456").
		Return(nil, accounts.ErrCurrent).Once()

	reply = h.page.Post(t, "/account/second-factor", url.Values{"current": {"wrong"}, "code": {"123456"}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Current password is incorrect.")
	assert.Contains(t, reply.Body, "JBSW Y3DP EHPK 3PXP", "a refusal keeps the key")

	local.EXPECT().AddApp(mock.Anything, "operator", secret.Secret("right"), "123456").
		Return([]secret.Secret{"K7QF2-MXR9W"}, nil).Once()

	reply = h.page.Post(t, "/account/second-factor", url.Values{"current": {"right"}, "code": {"123456"}})
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Equal(t, "no-store", reply.Header.Get("Cache-Control"))
	assert.Contains(t, reply.Body, `role="alertdialog"`)
	assert.Contains(t, reply.Body, "<li>K7QF2-MXR9W</li>")
}

// TestNewCodesDialog covers new recovery codes. A wrong code is refused. A
// right one shows the new codes. An account without an app gets no dialog.
func TestNewCodesDialog(t *testing.T) {
	t.Parallel()

	h, local, _ := newFactorFixture(t, true)
	assert.Contains(t, h.page.Get(t, "/account?dialog=new-codes").Body, `action="/account/second-factor/codes"`)
	assert.NotContains(t, h.page.Get(t, "/account?dialog=codes").Body, `role="alertdialog"`,
		"codes show only after a form")

	local.EXPECT().NewRecoveryCodes(mock.Anything, "operator", "000000").Return(nil, factors.ErrCode).Once()

	reply := h.page.Post(t, "/account/second-factor/codes", url.Values{"code": {"000000"}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "That code is wrong or was already used.")

	local.EXPECT().NewRecoveryCodes(mock.Anything, "operator", "123456").
		Return([]secret.Secret{"A2Z6M-HJ7KD"}, nil).Once()

	reply = h.page.Post(t, "/account/second-factor/codes", url.Values{"code": {"123456"}})
	assert.Contains(t, reply.Body, "<li>A2Z6M-HJ7KD</li>")

	h, _, _ = newFactorFixture(t, false)
	assert.NotContains(t, h.page.Get(t, "/account?dialog=new-codes").Body, `role="dialog"`)
}

// TestRemoveAppDialog covers removing the app. An account that must have
// one is told it adds one at its next sign-in. A throttled code is refused.
// A right code goes back to the page with a notice.
func TestRemoveAppDialog(t *testing.T) {
	t.Parallel()

	h, local, _ := newFactorFixture(t, true)
	local.EXPECT().RequiresSecondFactor(mock.Anything, "operator").Return(true, nil)

	reply := h.page.Get(t, "/account?dialog=remove-app")
	assert.Contains(t, reply.Body, "You'll add a new app or passkey at your next sign-in.")
	assert.Contains(t, reply.Body, `action="/account/second-factor/remove"`)

	local.EXPECT().RemoveApp(mock.Anything, "operator", "000000").
		Return(&accounts.ThrottledError{Wait: time.Minute}).Once()

	reply = h.page.Post(t, "/account/second-factor/remove", url.Values{"code": {"000000"}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Too many wrong attempts.")

	local.EXPECT().RemoveApp(mock.Anything, "operator", "123456").Return(nil).Once()

	reply = h.page.Post(t, "/account/second-factor/remove", url.Values{"code": {"123456"}})
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/account?done=app-removed", reply.Header.Get("Location"))
}
