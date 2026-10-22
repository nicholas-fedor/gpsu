// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/web/rest"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// TestOverviewSignedOut covers a page without a session: the browser is
// sent to sign in and brought back to the page afterwards.
func TestOverviewSignedOut(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	response, _ := fix.do(t, http.MethodGet, "/dashboards/abc", nil)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)
	assert.Equal(t, "/auth/login?next=%2Fdashboards%2Fabc", response.Header.Get("Location"))
}

// TestOverview covers the Overview of a signed-in viewer: the built-in
// dashboard with its chart drawn from the readings, the sidebar's server,
// the page's assets, and an unknown dashboard refused.
func TestOverview(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	record(t, fix, 30)

	callback := fix.signIn(t, "/", "viewers")
	require.Equal(t, http.StatusSeeOther, callback.StatusCode)
	assert.Equal(t, "/", callback.Header.Get("Location"))

	response, body := fix.do(t, http.MethodGet, "/", nil)
	require.Equal(t, http.StatusOK, response.StatusCode, body)
	assert.Equal(t, "text/html; charset=utf-8", response.Header.Get("Content-Type"))

	for _, want := range []string{
		"<title>Overview · gpsu</title>", ui.AssetPath("app.css"), `href="/servers/r730xd"`, "Last 24 hours",
		"Fan control", "Curve · 12%", "Events", "<svg", "<path", "CPU hottest", "Fan speed", "No readings yet.",
	} {
		assert.Contains(t, body, want)
	}

	assert.NotContains(t, body, "hidden:", "a viewer may see every widget of the built-in dashboard")

	assert.NotContains(t, body, `href="/settings"`, "viewers see no admin pages")

	response, _ = fix.do(t, http.MethodGet, "/dashboards/nothing", nil)
	assert.Equal(t, http.StatusNotFound, response.StatusCode)
}

// TestSignOutForm covers the sidebar's sign-out form: it ends the session and
// shows the signed-out page, and the next page asks to sign in again.
func TestSignOutForm(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.signIn(t, "/", "viewers")

	response, body := fix.do(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, response.StatusCode)

	var me rest.Me

	decode(t, body, &me)

	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, siteURL+"/auth/logout",
		strings.NewReader(url.Values{"_csrf": {me.CSRFToken}}.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Origin", siteURL)

	for name, value := range fix.cookies {
		request.AddCookie(&http.Cookie{Name: name, Value: value}) //nolint:exhaustruct // A request cookie.
	}

	signedOut, err := fix.app.app.Test(request, fiber.TestConfig{Timeout: 10 * time.Second})
	require.NoError(t, err)

	defer signedOut.Body.Close()

	page, err := io.ReadAll(signedOut.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, signedOut.StatusCode, string(page))
	assert.Contains(t, string(page), "Signed out")
	assert.Contains(t, string(page), `href="/auth/login"`)

	for _, cookie := range signedOut.Cookies() {
		fix.cookies[cookie.Name] = cookie.Value
	}

	response, _ = fix.do(t, http.MethodGet, "/", nil)
	assert.Equal(t, http.StatusSeeOther, response.StatusCode)
}

// TestOverrideFormNeedsToken covers a page's form posted by a signed-in
// browser: refused without the session's CSRF token, and applied with it.
func TestOverrideFormNeedsToken(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.signIn(t, "/", "operators")

	response, body := fix.do(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, response.StatusCode)

	var me rest.Me

	decode(t, body, &me)

	form := url.Values{"kind": {"fixed"}, "percent": {"40"}, "duration": {"30m"}}

	for token, want := range map[string]int{"": http.StatusForbidden, me.CSRFToken: http.StatusSeeOther} {
		fields := url.Values{}
		maps.Copy(fields, form)

		if token != "" {
			fields.Set("_csrf", token)
		}

		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, siteURL+"/servers/r730xd/override",
			strings.NewReader(fields.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.Header.Set("Origin", siteURL)

		for name, value := range fix.cookies {
			request.AddCookie(&http.Cookie{Name: name, Value: value}) //nolint:exhaustruct // A request cookie.
		}

		reply, err := fix.app.app.Test(request, fiber.TestConfig{Timeout: 10 * time.Second})
		require.NoError(t, err)
		require.NoError(t, reply.Body.Close())
		assert.Equal(t, want, reply.StatusCode, "token %q", token)
	}

	assert.NotNil(t, fix.app.deps.Overrides.Get("r730xd"))
}
