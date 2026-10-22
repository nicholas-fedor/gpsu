// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// TestBrowserSession covers signing in and signing out, and both are audited.
// It also covers the session sign-in starts and the CSRF token a change needs.
func TestBrowserSession(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	login, _ := fix.do(t, http.MethodGet, "/auth/login", nil, nil)
	before := fix.cookies[sessionCookie]
	require.NotEmpty(t, before)

	state, code := fix.provider.Authorize(t, login.Header.Get("Location"), map[string]any{
		"sub": "web-user", "aud": webID, "name": "Nick", "groups": []string{"admins"},
	})
	callback, _ := fix.do(t, http.MethodGet, "/auth/callback?state="+state+"&code="+code, nil, nil)
	require.Equal(t, http.StatusSeeOther, callback.StatusCode)
	assert.Equal(t, defaultNext, callback.Header.Get("Location"))
	assert.NotEqual(t, before, fix.cookies[sessionCookie], "the session ID changes at sign-in")

	status, caller := fix.me(t, nil)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, "web-user", caller.Subject)
	assert.Equal(t, auth.RoleAdmin, caller.Role)
	require.NotEmpty(t, caller.CSRFToken)

	refused, _ := fix.do(t, http.MethodPost, "/auth/logout", http.Header{"Origin": {siteURL}}, nil)
	assert.Equal(t, http.StatusForbidden, refused.StatusCode, "a change without its CSRF token is refused")

	loggedOut, _ := fix.do(t, http.MethodPost, "/auth/logout",
		http.Header{"Origin": {siteURL}, csrfHeader: {caller.CSRFToken}}, nil)
	assert.Equal(t, http.StatusNoContent, loggedOut.StatusCode)

	status, _ = fix.me(t, nil)
	assert.Equal(t, http.StatusUnauthorized, status)

	events, err := fix.store.Events(t.Context(), 10)
	require.NoError(t, err)

	actions := make([]string, 0, len(events))
	for _, event := range events {
		actions = append(actions, event.Action)
		assert.Equal(t, "web-user", event.Actor)
	}

	assert.Equal(t, []string{actionSignOut, "login-revoked", actionSignIn, "user-created"}, actions)
}

// TestSignOutForm covers the sidebar's sign-out form: it ends the session
// and shows the signed-out page.
func TestSignOutForm(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.signIn(t, "/", "viewers")

	_, caller := fix.me(t, nil)

	response, body := fix.do(t, http.MethodPost, "/auth/logout", http.Header{"Origin": {siteURL}},
		url.Values{layout.CSRFField: {caller.CSRFToken}})
	require.Equal(t, http.StatusOK, response.StatusCode, body)
	assert.Contains(t, body, "Signed out")
	assert.Contains(t, body, `href="/auth/login"`)

	status, _ := fix.me(t, nil)
	assert.Equal(t, http.StatusUnauthorized, status)
}

// TestSignInRedirects covers where a sign-in lands: a path on this site, and
// never another site.
func TestSignInRedirects(t *testing.T) {
	t.Parallel()

	for next, want := range map[string]string{
		"/api/v1/servers?x=1":  "/api/v1/servers?x=1",
		"//evil.example/":      defaultNext,
		"https://evil.example": defaultNext,
		"/\\evil.example":      defaultNext,
		"servers":              defaultNext,
	} {
		fix := newFixture(t)

		response := fix.signIn(t, next, "viewers")
		require.Equal(t, http.StatusSeeOther, response.StatusCode, next)
		assert.Equal(t, want, response.Header.Get("Location"), next)
	}
}

// TestSignInFails covers callbacks that fail. A callback fails with no sign-in
// in progress or with a forged state. It also fails on a provider error or for
// a user in no group.
func TestSignInFails(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	response, _ := fix.do(t, http.MethodGet, "/auth/callback?state=x&code=y", nil, nil)
	assert.Equal(t, http.StatusBadRequest, response.StatusCode)

	fix.do(t, http.MethodGet, "/auth/login", nil, nil)
	response, _ = fix.do(t, http.MethodGet, "/auth/callback?state=forged&code=y", nil, nil)
	assert.Equal(t, http.StatusUnauthorized, response.StatusCode)

	fix.do(t, http.MethodGet, "/auth/login", nil, nil)
	response, _ = fix.do(t, http.MethodGet, "/auth/callback?error=access_denied", nil, nil)
	assert.Equal(t, http.StatusUnauthorized, response.StatusCode)

	response = fix.signIn(t, "/", "nobody")
	assert.Equal(t, http.StatusForbidden, response.StatusCode)
}

// TestProviderDown covers sign-in while the identity provider is down.
func TestProviderDown(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.provider.SetDown(true)

	response, body := fix.do(t, http.MethodGet, "/auth/login", nil, nil)
	assert.Equal(t, http.StatusServiceUnavailable, response.StatusCode)
	assert.Contains(t, body, "identity provider unavailable")
}

// TestSafeNext covers the paths sign-in may land on.
func TestSafeNext(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "/x?y=1", safeNext("/x?y=1"))

	for _, next := range []string{"", "x", "//x", "/\\x", "https://x", "/x\r\nLocation: y", "/%zz"} {
		assert.Equal(t, defaultNext, safeNext(next), "%q", next)
	}
}
