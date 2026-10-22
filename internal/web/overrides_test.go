// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/overrides"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// send sends a request with a body and the given headers.
//
// Parameters:
//   - t: the test.
//   - fix: the fixture.
//   - method: the method.
//   - target: the path.
//   - body: the body.
//   - header: the headers.
//
// Returns:
//   - int: the status code.
//   - string: the response body.
func send(t *testing.T, fix *fixture, method, target, body string, header http.Header) (int, string) {
	t.Helper()

	request := httptest.NewRequestWithContext(t.Context(), method, siteURL+target, bytes.NewBufferString(body))
	request.Header = header.Clone()
	request.Header.Set("Content-Type", "application/json")

	for name, value := range fix.cookies {
		request.AddCookie(&http.Cookie{Name: name, Value: value}) //nolint:exhaustruct // A request cookie.
	}

	response, err := fix.app.app.Test(request, fiber.TestConfig{Timeout: 10 * time.Second})
	require.NoError(t, err)

	defer response.Body.Close()

	responseBody, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	return response.StatusCode, string(responseBody)
}

// TestOverrides covers an admin setting and clearing an override: it shows
// in the server's status and is audited with the admin's identity.
func TestOverrides(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	admin := fix.bearer(t, "admins")

	code, body := send(t, fix, http.MethodPut, "/api/v1/servers/r730xd/override",
		`{"kind":"fixed","percent":40,"duration":"30m"}`, admin)
	require.Equal(t, http.StatusOK, code, body)

	var override control.Override

	decode(t, body, &override)
	assert.Equal(t, control.OverrideFixed, override.Kind)
	assert.Equal(t, "cli-user", override.Actor)
	assert.WithinDuration(t, time.Now().Add(30*time.Minute), override.Expires, time.Minute)

	response, body := fix.do(t, http.MethodGet, "/api/v1/servers/r730xd", admin)
	require.Equal(t, http.StatusOK, response.StatusCode)

	var status rest.ServerStatus

	decode(t, body, &status)
	require.NotNil(t, status.Override)
	assert.InDelta(t, 40, status.Override.Percent, 0)

	code, _ = send(t, fix, http.MethodDelete, "/api/v1/servers/r730xd/override", "", admin)
	assert.Equal(t, http.StatusNoContent, code)

	response, body = fix.do(t, http.MethodGet, "/api/v1/servers/r730xd", admin)
	require.Equal(t, http.StatusOK, response.StatusCode)
	decode(t, body, &status)
	assert.Nil(t, status.Override)

	events, err := fix.history.Events(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, overrides.ActionClear, events[0].Action)
	assert.Equal(t, overrides.ActionSet, events[1].Action)
	assert.Equal(t, "r730xd", events[1].Server)
	assert.Equal(t, "cli-user", events[1].Actor)
	assert.Equal(t, "fixed 40% for 30m0s", events[1].Detail)
}

// TestOverridesRefused covers every override request refused: by a viewer,
// for an unknown server, with a bad body, and from a browser without its
// CSRF token.
func TestOverridesRefused(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	admin := fix.bearer(t, "admins")
	path := "/api/v1/servers/r730xd/override"

	code, _ := send(t, fix, http.MethodPut, path, `{"kind":"auto","duration":"1h"}`, fix.bearer(t, "viewers"))
	assert.Equal(t, http.StatusForbidden, code)

	code, _ = send(t, fix, http.MethodPut, "/api/v1/servers/r720/override", `{"kind":"auto","duration":"1h"}`, admin)
	assert.Equal(t, http.StatusNotFound, code)

	code, _ = send(t, fix, http.MethodDelete, "/api/v1/servers/r720/override", "", admin)
	assert.Equal(t, http.StatusNotFound, code)

	for _, body := range []string{
		`not json`,
		`{"kind":"auto"}`,
		`{"kind":"auto","duration":"25h"}`,
		`{"kind":"auto","duration":"-1h"}`,
		`{"kind":"fixed","percent":150,"duration":"1h"}`,
		`{"kind":"loud","duration":"1h"}`,
		`{"kind":"auto","duration":"1h","forever":true}`,
	} {
		code, _ = send(t, fix, http.MethodPut, path, body, admin)
		assert.Equal(t, http.StatusBadRequest, code, body)
	}

	fix.signIn(t, "/", "admins")

	code, _ = send(t, fix, http.MethodPut, path, `{"kind":"auto","duration":"1h"}`, http.Header{"Origin": {siteURL}})
	assert.Equal(t, http.StatusForbidden, code, "a browser's change needs its CSRF token")

	_, body := fix.do(t, http.MethodGet, "/api/v1/me", nil)

	var me rest.Me

	decode(t, body, &me)

	code, body = send(t, fix, http.MethodPut, path, `{"kind":"auto","duration":"1h"}`,
		http.Header{"Origin": {siteURL}, csrfHeader: {me.CSRFToken}})
	assert.Equal(t, http.StatusOK, code, body)
}
