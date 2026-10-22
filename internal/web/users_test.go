// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// tokenFor returns a command-line token's header for a registered user.
//
// Parameters:
//   - t: the test.
//   - fix: the fixture.
//   - subject: the user.
//   - sid: the token's sign-in.
//   - groups: the user's groups.
//
// Returns:
//   - http.Header: the header.
func tokenFor(t *testing.T, fix *fixture, subject, sid string, groups ...string) http.Header {
	t.Helper()

	fix.register(t, subject)

	token := fix.provider.Sign(t, map[string]any{"sub": subject, "aud": cliID, "groups": groups, "sid": sid})

	return http.Header{"Authorization": {"Bearer " + token}}
}

// TestUsersAdmin covers an admin managing users: listing, setting a role,
// the last admin kept, and refusals for bad requests and other roles.
func TestUsersAdmin(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	admin := tokenFor(t, fix, "admin", "a", "admins")
	viewer := tokenFor(t, fix, "viewer", "v", "viewers")

	response, body := fix.do(t, http.MethodGet, "/api/v1/users/me", viewer)
	require.Equal(t, http.StatusOK, response.StatusCode, body)
	fix.do(t, http.MethodGet, "/api/v1/users/me", admin)

	response, body = fix.do(t, http.MethodGet, "/api/v1/users", admin)
	require.Equal(t, http.StatusOK, response.StatusCode)

	var listed []users.User

	decode(t, body, &listed)
	require.Len(t, listed, 2)

	code, body := send(t, fix, http.MethodPatch, "/api/v1/users/viewer", `{"role":"operator"}`, admin)
	require.Equal(t, http.StatusOK, code, body)

	var changed users.User

	decode(t, body, &changed)
	assert.Equal(t, auth.RoleOperator, changed.Role)
	assert.Equal(t, auth.RoleViewer, changed.GroupRole)

	code, _ = send(t, fix, http.MethodPut, "/api/v1/servers/r730xd/override", `{"kind":"auto","duration":"1h"}`, viewer)
	assert.Equal(t, http.StatusOK, code, "the role set in gpsu applies on the next request")

	code, _ = send(t, fix, http.MethodPatch, "/api/v1/users/admin", `{"disabled":true}`, admin)
	assert.Equal(t, http.StatusConflict, code, "the last admin")

	for body, want := range map[string]int{
		`{}`:              http.StatusBadRequest,
		`{"role":"root"}`: http.StatusBadRequest,
		`{"color":"red"}`: http.StatusBadRequest,
	} {
		code, _ = send(t, fix, http.MethodPatch, "/api/v1/users/viewer", body, admin)
		assert.Equal(t, want, code, body)
	}

	code, _ = send(t, fix, http.MethodPatch, "/api/v1/users/nobody", `{"disabled":true}`, admin)
	assert.Equal(t, http.StatusNotFound, code)

	response, _ = fix.do(t, http.MethodGet, "/api/v1/users", viewer)
	assert.Equal(t, http.StatusForbidden, response.StatusCode)

	response, _ = fix.do(t, http.MethodGet, "/api/v1/users/admin", viewer)
	assert.Equal(t, http.StatusForbidden, response.StatusCode, "another user's record")

	response, _ = fix.do(t, http.MethodGet, "/api/v1/users/nobody", admin)
	assert.Equal(t, http.StatusNotFound, response.StatusCode)
}

// allowViewerTokens has an admin let viewers create personal API tokens.
//
// Parameters:
//   - t: the test.
//   - fix: the fixture.
//   - admin: the admin's credentials.
func allowViewerTokens(t *testing.T, fix *fixture, admin http.Header) {
	t.Helper()

	code, body := send(t, fix, http.MethodPut, "/api/v1/access",
		`{"roles":{"viewer":{"grants":{"createTokens":true}}}}`, admin)
	require.Equal(t, http.StatusOK, code, body)
}

// TestDisableTakesEffectAtOnce covers disabling a user: their command-line
// token and personal token stop working on the next request, and their
// event streams end.
func TestDisableTakesEffectAtOnce(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	admin := tokenFor(t, fix, "admin", "a", "admins")
	user := tokenFor(t, fix, "user", "u", "viewers")

	fix.do(t, http.MethodGet, "/api/v1/me", admin)
	allowViewerTokens(t, fix, admin)

	code, body := send(t, fix, http.MethodPost, "/api/v1/users/me/tokens", `{"name":"cron","duration":"24h"}`, user)
	require.Equal(t, http.StatusCreated, code, body)

	var created rest.CreatedToken

	decode(t, body, &created)

	personal := http.Header{"Authorization": {"Bearer " + created.Secret}}

	response, _ := fix.do(t, http.MethodGet, "/api/v1/me", personal)
	require.Equal(t, http.StatusOK, response.StatusCode)

	stream, _, ok := fix.app.deps.Live.Subscribe("user")
	require.True(t, ok)

	code, _ = send(t, fix, http.MethodPatch, "/api/v1/users/user", `{"disabled":true}`, admin)
	require.Equal(t, http.StatusOK, code)

	_, open := <-stream
	assert.False(t, open, "the user's event stream ends")

	for _, header := range []http.Header{user, personal} {
		response, body = fix.do(t, http.MethodGet, "/api/v1/me", header)
		assert.Equal(t, http.StatusForbidden, response.StatusCode)
		assert.JSONEq(t, `{"error":"no access for this user"}`, body)
	}
}

// TestPersonalTokens covers personal tokens: created only by their owner and
// not with another token, listed without secrets, and dead once deleted.
func TestPersonalTokens(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	admin := tokenFor(t, fix, "admin", "a", "admins")
	user := tokenFor(t, fix, "user", "u", "viewers")

	fix.do(t, http.MethodGet, "/api/v1/me", user)
	fix.do(t, http.MethodGet, "/api/v1/me", admin)

	code, _ := send(t, fix, http.MethodPost, "/api/v1/users/me/tokens", `{"name":"cron","duration":"24h"}`, user)
	require.Equal(t, http.StatusForbidden, code, "viewers start without tokens")

	allowViewerTokens(t, fix, admin)

	code, body := send(t, fix, http.MethodPost, "/api/v1/users/me/tokens", `{"name":"cron","duration":"24h"}`, user)
	require.Equal(t, http.StatusCreated, code, body)

	var created rest.CreatedToken

	decode(t, body, &created)
	assert.True(t, strings.HasPrefix(created.Secret, users.TokenPrefix))

	personal := http.Header{"Authorization": {"Bearer " + created.Secret}}

	response, body := fix.do(t, http.MethodGet, "/api/v1/users/me/tokens", user)
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.NotContains(t, body, created.Secret[len(users.TokenPrefix)+len(created.Token.ID)+1:],
		"the secret is never shown again")

	code, _ = send(t, fix, http.MethodPost, "/api/v1/users/me/tokens", `{"name":"more","duration":"1h"}`, personal)
	assert.Equal(t, http.StatusForbidden, code, "a token cannot make tokens")

	code, _ = send(t, fix, http.MethodPost, "/api/v1/users/user/tokens", `{"name":"x","duration":"1h"}`, admin)
	assert.Equal(t, http.StatusForbidden, code, "even an admin cannot make another user's token")

	for _, body := range []string{`{"name":"","duration":"1h"}`, `{"name":"x","duration":"9000h"}`, `{"name":"x"}`, `[]`} {
		code, _ = send(t, fix, http.MethodPost, "/api/v1/users/me/tokens", body, user)
		assert.Equal(t, http.StatusBadRequest, code, body)
	}

	response, _ = fix.do(t, http.MethodGet, "/api/v1/users/user/tokens", admin)
	assert.Equal(t, http.StatusOK, response.StatusCode, "an admin may list a user's tokens")

	code, _ = send(t, fix, http.MethodDelete, "/api/v1/users/admin/tokens/"+created.Token.ID, "", admin)
	assert.Equal(t, http.StatusNotFound, code, "the token is not the admin's")

	code, _ = send(t, fix, http.MethodDelete, "/api/v1/users/me/tokens/"+created.Token.ID, "", user)
	assert.Equal(t, http.StatusNoContent, code)

	response, _ = fix.do(t, http.MethodGet, "/api/v1/me", personal)
	assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
}

// TestLoginsAndSignOut covers a user's logins: listed with the current one
// marked, revoked one at a time, and all ended by a sign-out everywhere.
func TestLoginsAndSignOut(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	first := tokenFor(t, fix, "user", "first", "viewers")
	second := tokenFor(t, fix, "user", "second", "viewers")

	fix.do(t, http.MethodGet, "/api/v1/me", second)

	response, body := fix.do(t, http.MethodGet, "/api/v1/users/me/logins", first)
	require.Equal(t, http.StatusOK, response.StatusCode)

	var logins []rest.LoginView

	decode(t, body, &logins)
	require.Len(t, logins, 2)

	var other string

	for _, login := range logins {
		assert.Equal(t, "cli", login.Kind)

		if !login.Current {
			other = login.ID
		}
	}

	require.NotEmpty(t, other)

	code, _ := send(t, fix, http.MethodDelete, "/api/v1/users/me/logins/"+other, "", first)
	assert.Equal(t, http.StatusNoContent, code)

	response, _ = fix.do(t, http.MethodGet, "/api/v1/me", second)
	assert.Equal(t, http.StatusUnauthorized, response.StatusCode, "the revoked sign-in")

	code, _ = send(t, fix, http.MethodDelete, "/api/v1/users/me/logins/unknown", "", first)
	assert.Equal(t, http.StatusNotFound, code)

	code, _ = send(t, fix, http.MethodPost, "/api/v1/users/me/sign-out", "", first)
	assert.Equal(t, http.StatusNoContent, code)

	response, _ = fix.do(t, http.MethodGet, "/api/v1/me", first)
	assert.Equal(t, http.StatusUnauthorized, response.StatusCode, "signed out everywhere")

	code, _ = send(t, fix, http.MethodPost, "/api/v1/users/nobody/sign-out", "", tokenFor(t, fix, "a", "a", "admins"))
	assert.Equal(t, http.StatusNotFound, code)
}

// TestCLIUnregistered covers a command-line token of a user who has never
// signed in with a browser.
func TestCLIUnregistered(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	token := fix.provider.Sign(t, map[string]any{"sub": "stranger", "aud": cliID, "groups": []string{"admins"}})

	response, body := fix.do(t, http.MethodGet, "/api/v1/me", http.Header{"Authorization": {"Bearer " + token}})
	assert.Equal(t, http.StatusForbidden, response.StatusCode)
	assert.JSONEq(t, `{"error":"sign in with a browser first"}`, body)
}

// TestPreferencesAPI covers a user's preferences: read and saved by the user
// alone, with bad ones refused.
func TestPreferencesAPI(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	user := tokenFor(t, fix, "user", "u", "viewers")
	other := tokenFor(t, fix, "other", "o", "viewers")

	response, body := fix.do(t, http.MethodGet, "/api/v1/users/me/preferences", user)
	require.Equal(t, http.StatusOK, response.StatusCode, body)

	var preferences users.Preferences

	decode(t, body, &preferences)
	assert.Equal(t, users.DefaultPreferences(), preferences)

	saved := `{"theme":"dark","temperature":"celsius","clock":"24h","timeZone":"Europe/Berlin",` +
		`"startDashboard":"","defaultRange":"7d","live":true}`

	code, body := send(t, fix, http.MethodPut, "/api/v1/users/me/preferences", saved, user)
	require.Equal(t, http.StatusOK, code, body)

	response, body = fix.do(t, http.MethodGet, "/api/v1/users/me/preferences", user)
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.JSONEq(t, saved, body)

	code, _ = send(t, fix, http.MethodPut, "/api/v1/users/me/preferences", `{"theme":"neon"}`, user)
	assert.Equal(t, http.StatusBadRequest, code)

	code, _ = send(t, fix, http.MethodPut, "/api/v1/users/me/preferences", `[]`, user)
	assert.Equal(t, http.StatusBadRequest, code)

	response, _ = fix.do(t, http.MethodGet, "/api/v1/users/user/preferences", other)
	assert.Equal(t, http.StatusForbidden, response.StatusCode, "preferences are private")
}
