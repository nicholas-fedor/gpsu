// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/factors"
	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/totp"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// appKey finds the app's key on the page that adds an app.
var appKey = regexp.MustCompile(`<code[^>]*>([A-Z2-7 ]+)</code>`)

// recoveryCode finds the recovery codes on the page that shows them.
var recoveryCode = regexp.MustCompile(`<li>([A-Z2-7]{5}-[A-Z2-7]{5})</li>`)

// newFactorFixture returns a fixture with one local admin named "admin", a
// seal key, and passkeys at the site's host. The admin has no second factor
// yet.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *fixture: the fixture.
func newFactorFixture(t *testing.T) *fixture {
	t.Helper()

	hash, err := password.Parse(adminHash)
	require.NoError(t, err)

	key, err := seal.NewKey(secret.Secret(strings.Repeat("k", 32)))
	require.NoError(t, err)

	public, err := url.Parse(siteURL)
	require.NoError(t, err)

	return newFixtureLocal(t, siteURL, false, func(database *store.Store) localParts {
		_, err := accounts.Import(t.Context(), database,
			[]accounts.FileAccount{{Username: "admin", Role: auth.RoleAdmin, Hash: hash}}, time.Now())
		require.NoError(t, err)

		seconds := factors.New(factors.Config{
			Store: database, Codes: database, Passkeys: database, Audit: database, Keys: seal.NewKeyring(key),
			Site: public, Log: discard{}, Now: time.Now,
		})

		local, err := accounts.New(&accounts.Config{
			Limits: signin.New(signin.Config{Store: database, Log: nil, Now: nil}), Store: database,
			Owners: database, Factors: seconds, Passkeys: seconds, Log: nil, Now: nil,
		})
		require.NoError(t, err)

		return localParts{local: local, owner: nil, factors: seconds}
	})
}

// submit posts a page's form with the page's CSRF token.
//
// Parameters:
//   - t: the test.
//   - page: the page's HTML.
//   - action: where the form posts.
//   - form: the form without the token.
//
// Returns:
//   - reply: the response.
//   - string: its body.
func (f *fixture) submit(t *testing.T, page, action string, form url.Values) (reply, string) {
	t.Helper()

	match := tokenField.FindStringSubmatch(page)
	require.Len(t, match, 2, "the page carries a CSRF token")

	form.Set(ui.CSRFField, match[1])

	return f.do(t, http.MethodPost, action, http.Header{"Origin": {siteURL}}, form)
}

// enroll signs the admin in and adds their app. It then forgets the
// browser's cookies.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - secret.Secret: the app's key.
//   - []string: the recovery codes.
func (f *fixture) enroll(t *testing.T) (secret.Secret, []string) {
	t.Helper()

	response, _ := f.passwordSignIn(t, "admin", adminPassword, "/")
	require.Equal(t, "/auth/second-factor", response.Header.Get("Location"))

	_, page := f.do(t, http.MethodGet, "/auth/second-factor", nil, nil)

	match := appKey.FindStringSubmatch(page)
	require.Len(t, match, 2, "the page shows the app's key")

	key := secret.Secret(strings.ReplaceAll(match[1], " ", ""))

	_, saved := f.submit(t, page, "/auth/second-factor", url.Values{"code": {appCode(t, key, 0)}})
	_, _ = f.submit(t, saved, "/auth/second-factor/done", url.Values{})

	codes := make([]string, 0, 10)
	for _, found := range recoveryCode.FindAllStringSubmatch(saved, -1) {
		codes = append(codes, found[1])
	}

	f.cookies = map[string]string{}

	return key, codes
}

// appCode returns the app's code a number of steps from now.
//
// Parameters:
//   - t: the test.
//   - key: the app's key.
//   - ahead: how many steps from now.
//
// Returns:
//   - string: the code.
func appCode(t *testing.T, key secret.Secret, ahead uint64) string {
	t.Helper()

	code, err := totp.Code(key, totp.StepOf(time.Now())+ahead)
	require.NoError(t, err)

	return code
}

// TestAddAppAtSignIn covers an admin without an app. The password leads to
// the page that adds one under a new session ID. The session is not signed
// in until the app is added and its recovery codes are shown. A wrong code
// keeps the same key. The browser then lands where it asked.
func TestAddAppAtSignIn(t *testing.T) {
	t.Parallel()

	fix := newFactorFixture(t)

	_, _ = fix.do(t, http.MethodGet, "/auth/login", nil, nil)
	before := fix.cookies[sessionCookie]

	response, _ := fix.passwordSignIn(t, "admin", adminPassword, "/audit")
	require.Equal(t, http.StatusSeeOther, response.StatusCode)
	assert.Equal(t, "/auth/second-factor", response.Header.Get("Location"))
	assert.NotEqual(t, before, fix.cookies[sessionCookie], "the session ID changes before the second factor")

	status, _ := fix.me(t, nil)
	assert.Equal(t, http.StatusUnauthorized, status, "a sign-in that waits is not signed in")

	wrongPage, _ := fix.do(t, http.MethodGet, "/auth/verify", nil, nil)
	assert.Equal(t, "/auth/login", wrongPage.Header.Get("Location"), "the code page needs a sign-in waiting for a code")

	page, body := fix.do(t, http.MethodGet, "/auth/second-factor", nil, nil)
	require.Equal(t, http.StatusOK, page.StatusCode)
	assert.Equal(t, "no-store", page.Header.Get("Cache-Control"))
	assert.Contains(t, body, "<svg")

	key := appKey.FindStringSubmatch(body)
	require.Len(t, key, 2)

	refused, again := fix.submit(t, body, "/auth/second-factor", url.Values{"code": {"000000"}})
	assert.Equal(t, http.StatusBadRequest, refused.StatusCode)
	assert.Contains(t, again, "That code is wrong or was already used.")
	assert.Contains(t, again, key[0], "a wrong code keeps the same key")

	added, saved := fix.submit(t, again, "/auth/second-factor", url.Values{
		"code": {appCode(t, secret.Secret(strings.ReplaceAll(key[1], " ", "")), 0)},
	})
	require.Equal(t, http.StatusOK, added.StatusCode)
	assert.Equal(t, "no-store", added.Header.Get("Cache-Control"))
	assert.Len(t, recoveryCode.FindAllStringSubmatch(saved, -1), 10)

	status, _ = fix.me(t, nil)
	assert.Equal(t, http.StatusUnauthorized, status, "the codes show before the sign-in finishes")

	done, _ := fix.submit(t, saved, "/auth/second-factor/done", url.Values{})
	require.Equal(t, http.StatusSeeOther, done.StatusCode)
	assert.Equal(t, "/audit", done.Header.Get("Location"))

	status, caller := fix.me(t, nil)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, "local:admin", caller.Subject)
}

// TestCodeAtSignIn covers an account with an app. The password leads to the
// code page. A wrong code is refused. A recovery code works in lowercase. A
// code from the app works too.
func TestCodeAtSignIn(t *testing.T) {
	t.Parallel()

	fix := newFactorFixture(t)
	key, codes := fix.enroll(t)
	require.Len(t, codes, 10)

	response, _ := fix.passwordSignIn(t, "admin", adminPassword, "/audit")
	require.Equal(t, "/auth/verify", response.Header.Get("Location"))

	page, body := fix.do(t, http.MethodGet, "/auth/verify", nil, nil)
	require.Equal(t, http.StatusOK, page.StatusCode)
	assert.Contains(t, body, "signing in as admin")

	refused, again := fix.submit(t, body, "/auth/verify", url.Values{"code": {"000000"}})
	assert.Equal(t, http.StatusUnauthorized, refused.StatusCode)
	assert.Contains(t, again, wrongCode)

	signed, _ := fix.submit(t, again, "/auth/verify", url.Values{"code": {strings.ToLower(codes[0])}})
	require.Equal(t, http.StatusSeeOther, signed.StatusCode)
	assert.Equal(t, "/audit", signed.Header.Get("Location"))

	status, _ := fix.me(t, nil)
	assert.Equal(t, http.StatusOK, status)

	fix.cookies = map[string]string{}

	_, _ = fix.passwordSignIn(t, "admin", adminPassword, "/")
	_, body = fix.do(t, http.MethodGet, "/auth/verify", nil, nil)

	signed, _ = fix.submit(t, body, "/auth/verify", url.Values{"code": {appCode(t, key, 1)}})
	assert.Equal(t, http.StatusSeeOther, signed.StatusCode)
}

// TestCodeThrottle covers wrong codes. They count like wrong passwords. Five
// are free. The next code waits and says how long. The password waits too.
func TestCodeThrottle(t *testing.T) {
	t.Parallel()

	fix := newFactorFixture(t)
	_, _ = fix.enroll(t)

	_, _ = fix.passwordSignIn(t, "admin", adminPassword, "/")
	_, body := fix.do(t, http.MethodGet, "/auth/verify", nil, nil)

	for range 5 {
		var refused reply

		refused, body = fix.submit(t, body, "/auth/verify", url.Values{"code": {"000000"}})
		require.Equal(t, http.StatusUnauthorized, refused.StatusCode)
	}

	throttled, body := fix.submit(t, body, "/auth/verify", url.Values{"code": {"000000"}})
	assert.Equal(t, http.StatusTooManyRequests, throttled.StatusCode)
	assert.NotEmpty(t, throttled.Header.Get("Retry-After"))
	assert.Contains(t, body, "Too many failed sign-ins for this username.")

	fix.cookies = map[string]string{}

	response, _ := fix.passwordSignIn(t, "admin", adminPassword, "/")
	assert.Equal(t, http.StatusTooManyRequests, response.StatusCode, "the password waits with the code")
}
