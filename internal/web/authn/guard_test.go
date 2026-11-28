// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/users"
)

// TestAuthenticateSignedOut covers a request without a session or token.
func TestAuthenticateSignedOut(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	response, body := fix.do(t, http.MethodGet, "/api/me", nil, nil)
	assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
	assert.Contains(t, body, "sign in first")
}

// TestBearer covers command-line tokens. Roles come from groups. No session
// or CSRF token is needed. A user never seen in a browser is refused.
// A failed token never falls back to the session.
func TestBearer(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	response, body := fix.do(t, http.MethodGet, "/api/me", fix.bearer(t, "web-user", "viewers"), nil)
	assert.Equal(t, http.StatusForbidden, response.StatusCode)
	assert.Contains(t, body, "sign in with a browser first")

	fix.signIn(t, "/", "admins")
	fix.cookies = make(map[string]string)

	status, caller := fix.me(t, fix.bearer(t, "web-user", "viewers"))
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, auth.RoleViewer, caller.Role)
	assert.Equal(t, users.ViaCLI, caller.Via)
	assert.Empty(t, caller.CSRFToken)
	assert.Empty(t, fix.cookies, "a bearer request starts no session")

	response, _ = fix.do(t, http.MethodPost, "/api/change", fix.bearer(t, "web-user", "viewers"), nil)
	assert.Equal(t, http.StatusOK, response.StatusCode, "a bearer change needs no CSRF token")

	status, _ = fix.me(t, fix.bearer(t, "web-user", "nobody"))
	assert.Equal(t, http.StatusForbidden, status)

	fix.signIn(t, "/", "admins")

	for _, header := range []string{"Bearer forged", "bearer forged", "Bearer"} {
		status, _ = fix.me(t, http.Header{"Authorization": {header}})
		assert.Equal(t, http.StatusUnauthorized, status, "%s does not fall back to the session", header)
	}
}

// TestBehindBasicAuth covers a browser behind a proxy that asks for basic
// authentication. The browser resends those credentials with every request.
// They are no token. The pages and the API still use the browser's session.
// A change still needs the session's CSRF token.
func TestBehindBasicAuth(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.signIn(t, "/", "viewers")

	basic := http.Header{"Authorization": {"Basic dXNlcjpwYXNz"}}

	response, _ := fix.do(t, http.MethodGet, "/page", basic, nil)
	assert.Equal(t, http.StatusOK, response.StatusCode)

	status, caller := fix.me(t, basic)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, users.ViaBrowser, caller.Via)

	response, _ = fix.do(t, http.MethodPost, "/page", basic, url.Values{})
	assert.Equal(t, http.StatusForbidden, response.StatusCode, "a change without the CSRF token is refused")
}

// TestBearerOnBrowserRoutes covers a bearer token sent to a page or to a
// sign-in route. Only the API reads tokens. The request is refused and says
// so.
func TestBearerOnBrowserRoutes(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	token := fix.bearer(t, "web-user", "viewers")

	response, body := fix.do(t, http.MethodGet, "/page", token, nil)
	assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
	assert.Contains(t, body, "tokens work only with the API")

	response, _ = fix.do(t, http.MethodGet, "/auth/login", token, nil)
	assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
}

// TestPersonalToken covers a personal API token. It has its owner's role. It
// only reads while the role's tokens may only read.
func TestPersonalToken(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.signIn(t, "/", "admins")
	fix.cookies = make(map[string]string)

	_, secret, err := fix.users.CreateToken(t.Context(), "web-user", "ci", time.Hour)
	require.NoError(t, err)

	personal := http.Header{"Authorization": {"Bearer " + secret}}

	status, caller := fix.me(t, personal)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, users.ViaToken, caller.Via)
	assert.Equal(t, auth.RoleAdmin, caller.Role)

	response, _ := fix.do(t, http.MethodPost, "/api/change", personal, nil)
	assert.Equal(t, http.StatusOK, response.StatusCode, "an admin's token acts with the admin role")

	require.NoError(t, fix.users.SignOutEverywhere(t.Context(), "web-user", "web-user"))

	status, _ = fix.me(t, personal)
	assert.Equal(t, http.StatusUnauthorized, status, "signing out everywhere ends the token")

	status, _ = fix.me(t, http.Header{"Authorization": {"Bearer " + users.TokenPrefix + "forged"}})
	assert.Equal(t, http.StatusUnauthorized, status)
}

// TestReadOnlyToken covers a token that may only read. Reads pass. A change
// is refused before it runs.
func TestReadOnlyToken(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.signIn(t, "/", "viewers")
	fix.cookies = make(map[string]string)

	_, secret, err := fix.users.CreateToken(t.Context(), "web-user", "ci", time.Hour)
	require.NoError(t, err)

	personal := http.Header{"Authorization": {"Bearer " + secret}}

	status, _ := fix.me(t, personal)
	assert.Equal(t, http.StatusOK, status)

	response, body := fix.do(t, http.MethodPost, "/api/change", personal, nil)
	assert.Equal(t, http.StatusForbidden, response.StatusCode)
	assert.Contains(t, body, "may only read")
}

// TestSignedIn covers a page. A browser without a session is sent to sign in
// and back. A signed-in one gets the page until its login ends.
func TestSignedIn(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	response, _ := fix.do(t, http.MethodGet, "/page?x=1", nil, nil)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)
	assert.Equal(t, "/auth/login?next=%2Fpage%3Fx%3D1", response.Header.Get("Location"))

	fix.signIn(t, "/page", "viewers")

	response, _ = fix.do(t, http.MethodGet, "/page", nil, nil)
	assert.Equal(t, http.StatusOK, response.StatusCode)

	require.NoError(t, fix.users.SignOutEverywhere(t.Context(), "web-user", "web-user"))

	response, _ = fix.do(t, http.MethodGet, "/page", nil, nil)
	assert.Equal(t, http.StatusSeeOther, response.StatusCode, "an ended login signs in again")
}

// TestSignedInFromHTMX covers a signed-out request htmx made. It gets a 401
// rather than a redirect. Its HX-Redirect header sends the page it came from
// to sign in. A live stream's reconnect then backs off instead of landing on
// the sign-in page. A page htmx did not name falls back to the Overview.
func TestSignedInFromHTMX(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	response, _ := fix.do(t, http.MethodGet, "/page", http.Header{
		"Hx-Request": {"true"}, "Hx-Current-Url": {siteURL + "/servers/r730xd?range=1h"},
	}, nil)
	assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
	assert.Equal(t, "/auth/login?next=%2Fservers%2Fr730xd%3Frange%3D1h", response.Header.Get("Hx-Redirect"))

	for _, current := range []string{"", "https://evil.example//x", "::"} {
		response, _ = fix.do(t, http.MethodGet, "/page", http.Header{
			"Hx-Request": {"true"}, "Hx-Current-Url": {current},
		}, nil)
		assert.Equal(t, http.StatusUnauthorized, response.StatusCode, current)
		assert.Equal(t, "/auth/login?next=%2F", response.Header.Get("Hx-Redirect"), current)
	}
}

// TestSignInPagesNotLimited covers a signed-out tab that keeps reloading. Its
// visits to the sign-in page are never refused. Its user can still sign in.
// Only the requests that check credentials are rate limited.
func TestSignInPagesNotLimited(t *testing.T) {
	t.Parallel()

	fix := newLocalFixture(t, false)

	for range 2 * signInLimit {
		response, _ := fix.do(t, http.MethodGet, "/auth/login?next=%2F", nil, nil)
		require.Equal(t, http.StatusOK, response.StatusCode)
	}

	response, _ := fix.passwordSignIn(t, "admin", adminPassword, "/")
	assert.Equal(t, http.StatusSeeOther, response.StatusCode)

	clear(fix.cookies)

	for attempt := range signInLimit {
		fix.passwordSignIn(t, "nobody-"+strconv.Itoa(attempt), "wrong horse battery staple", "/")
	}

	response, body := fix.passwordSignIn(t, "nobody", "wrong horse battery staple", "/")
	assert.Equal(t, http.StatusTooManyRequests, response.StatusCode, "posting credentials stays limited")
	assert.Equal(t, "too many sign-in requests. Wait a minute", body)
}

// TestClientOf covers a login's client: its User-Agent kept within bounds.
func TestClientOf(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	long := strings.Repeat("x", maxUserAgent+10)

	login, _ := fix.do(t, http.MethodGet, "/auth/login", http.Header{"User-Agent": {long}}, nil)
	require.Equal(t, http.StatusSeeOther, login.StatusCode)

	fix.signIn(t, "/", "viewers")

	logins, err := fix.store.Logins(t.Context(), "web-user", time.Now())
	require.NoError(t, err)
	require.NotEmpty(t, logins)
	assert.LessOrEqual(t, len(logins[0].UserAgent), maxUserAgent)
}
