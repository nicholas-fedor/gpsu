// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"net/http"
	"net/url"
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// adminPassword is the password of [adminHash].
const adminPassword = "correct horse battery staple"

// adminHash is a cheap hash of [adminPassword] from the reference argon2
// command.
const adminHash = "$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$QKHrg5tayLGcN+Y0HVPNaBqykOVLUxlMkZycXE1uWRM"

// tokenField finds the CSRF token in a page's form.
var tokenField = regexp.MustCompile(`name="_csrf" value="([^"]+)"`)

// addAdmin adds the local account admin with a password hash and the admin
// role.
//
// Parameters:
//   - t: the test.
//   - database: the store.
//   - hash: the password hash.
func addAdmin(t *testing.T, database *store.Store, hash string) {
	t.Helper()

	now := time.Now()

	require.NoError(t, database.CreateAccount(t.Context(), &store.NewAccount{
		Account: store.Account{
			Created: now, Changed: time.Time{}, Subject: "local:admin", Username: "admin", CreatedBy: "setup",
			PasswordHash: "",
		},
		Name: "", Role: "admin",
		Link: store.SetupLink{Created: now, Expires: now.Add(time.Hour), Subject: "local:admin", SecretHash: []byte("x")},
	}))
	require.NoError(t, database.ChangePassword(t.Context(), "local:admin", hash, now, ""))
}

// newLocalFixture returns a fixture with one local admin named "admin".
//
// Parameters:
//   - t: the test.
//   - withProvider: whether the identity provider is offered too.
//
// Returns:
//   - *fixture: the fixture.
func newLocalFixture(t *testing.T, withProvider bool) *fixture {
	t.Helper()

	return newFixtureWith(t, siteURL, withProvider, func(database *store.Store) Local {
		addAdmin(t, database, adminHash)

		local, err := accounts.New(&accounts.Config{
			Limits: signin.New(signin.Config{Store: database, Log: nil, Now: nil}), Store: database, Owners: database, Log: nil, Now: nil,
		})
		require.NoError(t, err)

		return local
	})
}

// passwordSignIn loads the sign-in page. It then posts the page's form.
//
// Parameters:
//   - t: the test.
//   - username: the username.
//   - typed: the password.
//   - next: where to land.
//
// Returns:
//   - reply: the post's response.
//   - string: its body.
func (f *fixture) passwordSignIn(t *testing.T, username, typed, next string) (reply, string) {
	t.Helper()

	page, body := f.do(t, http.MethodGet, "/auth/login?next="+url.QueryEscape(next), nil, nil)
	require.Equal(t, http.StatusOK, page.StatusCode)

	match := tokenField.FindStringSubmatch(body)
	require.Len(t, match, 2, "the page carries a CSRF token")

	return f.do(t, http.MethodPost, "/auth/login", http.Header{"Origin": {siteURL}}, url.Values{
		ui.CSRFField: {match[1]}, "username": {username}, "password": {typed}, "next": {next},
	})
}

// TestPasswordSignIn covers a local account's sign-in from the page to a
// signed-in request. The session ID changes. The browser lands where it
// asked. The sign-in is audited under the account's subject. A browser
// already signed in skips the page.
func TestPasswordSignIn(t *testing.T) {
	t.Parallel()

	fix := newLocalFixture(t, false)

	page, body := fix.do(t, http.MethodGet, "/auth/login", nil, nil)
	require.Equal(t, http.StatusOK, page.StatusCode)
	assert.Contains(t, body, `action="/auth/login"`)
	assert.Equal(t, "no-store", page.Header.Get("Cache-Control"))

	before := fix.cookies[sessionCookie]

	response, _ := fix.passwordSignIn(t, "Admin", adminPassword, "/servers/r730xd")
	require.Equal(t, http.StatusSeeOther, response.StatusCode)
	assert.Equal(t, "/servers/r730xd", response.Header.Get("Location"))
	assert.NotEqual(t, before, fix.cookies[sessionCookie], "the session ID changes at sign-in")

	status, caller := fix.me(t, nil)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, "local:admin", caller.Subject)
	assert.Equal(t, auth.RoleAdmin, caller.Role)
	assert.Equal(t, users.ViaBrowser, caller.Via)

	again, _ := fix.do(t, http.MethodGet, "/auth/login?next=%2Faudit", nil, nil)
	assert.Equal(t, http.StatusSeeOther, again.StatusCode)
	assert.Equal(t, "/audit", again.Header.Get("Location"))

	events, err := fix.store.Events(t.Context(), 10)
	require.NoError(t, err)
	require.NotEmpty(t, events)
	assert.Equal(t, actionSignIn, events[0].Action)
	assert.Equal(t, "local:admin", events[0].Actor)
}

// TestPasswordSignInRefused covers a wrong password. The page comes back with
// the username kept and one message for any refusal. A form without its CSRF
// token is refused before the password is checked.
func TestPasswordSignInRefused(t *testing.T) {
	t.Parallel()

	fix := newLocalFixture(t, false)

	response, body := fix.passwordSignIn(t, "admin", "wrong horse battery staple", "/")
	require.Equal(t, http.StatusUnauthorized, response.StatusCode)
	assert.Contains(t, body, refusedMessage)
	assert.Contains(t, body, `name="username" value="admin"`)

	status, _ := fix.me(t, nil)
	assert.Equal(t, http.StatusUnauthorized, status)

	forged, _ := fix.do(t, http.MethodPost, "/auth/login", http.Header{"Origin": {siteURL}}, url.Values{
		"username": {"admin"}, "password": {adminPassword},
	})
	assert.Equal(t, http.StatusForbidden, forged.StatusCode)
}

// TestPasswordSignInThrottled covers a username that keeps failing. After
// five failures, the page says how long to wait and Retry-After says it in
// seconds.
func TestPasswordSignInThrottled(t *testing.T) {
	t.Parallel()

	fix := newLocalFixture(t, false)

	for range 5 {
		response, _ := fix.passwordSignIn(t, "admin", "wrong", "/")
		require.Equal(t, http.StatusUnauthorized, response.StatusCode)
	}

	response, body := fix.passwordSignIn(t, "admin", adminPassword, "/")
	require.Equal(t, http.StatusTooManyRequests, response.StatusCode)
	assert.Equal(t, "30", response.Header.Get("Retry-After"))
	assert.Contains(t, body, "Try again in 30 seconds.")
}

// TestPasswordSignInDisabled covers a local account an admin disabled. Its
// right password no longer signs in.
func TestPasswordSignInDisabled(t *testing.T) {
	t.Parallel()

	fix := newLocalFixture(t, false)

	response, _ := fix.passwordSignIn(t, "admin", adminPassword, "/")
	require.Equal(t, http.StatusSeeOther, response.StatusCode)

	// Another admin keeps gpsu with an admin after this one is disabled.
	_, _, err := fix.store.SeeUser(t.Context(), store.Sighting{
		Subject: "local:other", Name: "other", Email: "", GroupRole: string(auth.RoleAdmin),
	}, time.Now())
	require.NoError(t, err)

	disabled := true
	_, err = fix.store.ChangeUser(t.Context(), "local:admin", store.UserChange{RoleOverride: nil, Disabled: &disabled})
	require.NoError(t, err)

	fix.cookies = map[string]string{}

	response, _ = fix.passwordSignIn(t, "admin", adminPassword, "/")
	assert.Equal(t, http.StatusForbidden, response.StatusCode)
}

// TestLocalOnlyRoutes covers local accounts without a provider. The page
// offers no provider. The provider's routes are absent. The command line
// lists no clients. A provider's token is refused.
func TestLocalOnlyRoutes(t *testing.T) {
	t.Parallel()

	fix := newLocalFixture(t, false)

	_, body := fix.do(t, http.MethodGet, "/auth/login", nil, nil)
	assert.NotContains(t, body, "/auth/oidc")

	for _, path := range []string{"/auth/oidc", "/auth/callback?state=x&code=y"} {
		response, _ := fix.do(t, http.MethodGet, path, nil, nil)
		assert.Equal(t, http.StatusNotFound, response.StatusCode, path)
	}

	response, cli := fix.do(t, http.MethodGet, "/auth/cli", nil, nil)
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.JSONEq(t, `{"clients": []}`, cli)

	status, _ := fix.me(t, fix.bearer(t, "web-user", "admins"))
	assert.Equal(t, http.StatusUnauthorized, status)
}

// TestLocalWithProvider covers local accounts beside a provider. The page
// offers the provider under a generic name. /auth/oidc starts its sign-in.
func TestLocalWithProvider(t *testing.T) {
	t.Parallel()

	fix := newLocalFixture(t, true)

	_, body := fix.do(t, http.MethodGet, "/auth/login?next=%2Faudit", nil, nil)
	assert.Contains(t, body, "Sign in with single sign-on")
	assert.Contains(t, body, `href="/auth/oidc?next=%2Faudit"`)

	response, _ := fix.do(t, http.MethodGet, "/auth/oidc?next=%2Faudit", nil, nil)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)
	assert.Contains(t, response.Header.Get("Location"), fix.provider.Issuer())
}

// TestWaitText covers how a wait reads.
func TestWaitText(t *testing.T) {
	t.Parallel()

	for wait, want := range map[time.Duration]string{
		time.Millisecond: "1 second", 30 * time.Second: "30 seconds", 29500 * time.Millisecond: "30 seconds",
		time.Minute: "60 seconds", 61 * time.Second: "2 minutes", 15 * time.Minute: "15 minutes",
	} {
		assert.Equal(t, want, waitText(wait), "%+v", wait)
	}
}
