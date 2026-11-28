// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/web/browser"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// newPassword is long enough to set through a setup link.
const newPassword = "riley's long enough passphrase"

// newSetupFixture returns a fixture whose admin added riley as a viewer.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *fixture: the fixture.
//   - string: the path of riley's setup link.
func newSetupFixture(t *testing.T) (*fixture, string) {
	t.Helper()

	var service *accounts.Service

	fix := newFixtureWith(t, siteURL, false, func(database *store.Store) Local {
		var err error

		service, err = accounts.New(&accounts.Config{
			Limits: signin.New(signin.Config{Store: database, Log: nil, Now: nil}), Store: database, Owners: database, Log: nil, Now: nil,
		})
		require.NoError(t, err)

		return service
	})

	link, err := service.Add(t.Context(), "local:admin", accounts.NewAccount{
		Username: "riley", Name: "Riley Park", Role: auth.RoleViewer,
	})
	require.NoError(t, err)

	return fix, "/auth/setup/" + link.Secret.Reveal()
}

// postSetup posts the setup form with the token from the link's page.
//
// Parameters:
//   - t: the test.
//   - path: the link's path.
//   - typed: the new password.
//   - confirm: the new password again.
//
// Returns:
//   - reply: the post's response.
//   - string: its body.
func (f *fixture) postSetup(t *testing.T, path, typed, confirm string) (reply, string) {
	t.Helper()

	_, body := f.do(t, http.MethodGet, path, nil, nil)

	match := tokenField.FindStringSubmatch(body)
	require.Len(t, match, 2, "the page carries a CSRF token")

	return f.do(t, http.MethodPost, path, http.Header{"Origin": {siteURL}}, url.Values{
		ui.CSRFField: {match[1]}, "password": {typed}, "confirm": {confirm},
	})
}

// TestSetupLinkPage covers opening a setup link. The page names the account.
// No cache keeps it, since its address holds the link's secret. The page
// sets no referrer policy of its own. The site's policy lets its form's POST
// carry the origin the CSRF check needs.
func TestSetupLinkPage(t *testing.T) {
	t.Parallel()

	fix, path := newSetupFixture(t)

	page, body := fix.do(t, http.MethodGet, path, nil, nil)
	require.Equal(t, http.StatusOK, page.StatusCode)
	assert.Contains(t, body, "For riley on gpsu.")
	assert.Contains(t, body, `action="`+path+`"`)
	assert.Equal(t, "no-store", page.Header.Get("Cache-Control"))
	assert.Empty(t, page.Header.Get("Referrer-Policy"))

	gone, body := fix.do(t, http.MethodGet, "/auth/setup/NOSUCHLINK", nil, nil)
	assert.Equal(t, http.StatusGone, gone.StatusCode)
	assert.Contains(t, body, "This link no longer works")
}

// TestSetupLinkSignsIn covers setting a password through a link. Passwords
// that differ or are too short are refused with the reason. A good one signs
// the user in as the account. The link then no longer works.
func TestSetupLinkSignsIn(t *testing.T) {
	t.Parallel()

	fix, path := newSetupFixture(t)

	refused, body := fix.postSetup(t, path, newPassword, newPassword+"!")
	require.Equal(t, http.StatusBadRequest, refused.StatusCode)
	assert.Contains(t, body, "The passwords differ.")

	refused, body = fix.postSetup(t, path, "short", "short")
	require.Equal(t, http.StatusBadRequest, refused.StatusCode)
	assert.Contains(t, body, "Use at least 15 characters.")

	done, _ := fix.postSetup(t, path, newPassword, newPassword)
	require.Equal(t, http.StatusSeeOther, done.StatusCode)
	assert.Equal(t, browser.Home, done.Header.Get("Location"))

	status, caller := fix.me(t, nil)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, "local:riley", caller.Subject)
	assert.Equal(t, auth.RoleViewer, caller.Role)

	again, _ := fix.do(t, http.MethodGet, path, nil, nil)
	assert.Equal(t, http.StatusGone, again.StatusCode, "a link works once")
}
