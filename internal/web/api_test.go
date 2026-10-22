// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/auth/authtest"
	"github.com/nicholas-fedor/gpsu/internal/charts"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/overrides"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// Test clients and site.
const (
	webID   = "gpsu-web"
	cliID   = "gpsu-cli"
	siteURL = "http://gpsu.example"
)

// discard drops every log message.
type discard struct{}

// reply is a response's status and headers, read before its body closed.
type reply struct {
	// Header are the response headers.
	Header http.Header

	// StatusCode is the status code.
	StatusCode int
}

// book is an in-memory override book.
type book struct {
	// overrides are the overrides, by server.
	overrides map[string]control.Override

	// mu guards overrides.
	mu sync.Mutex
}

// Clear ends a server's override.
//
// Parameters:
//   - ctx: unused.
//   - server: the server's name.
//
// Returns:
//   - error: always nil.
func (b *book) Clear(_ context.Context, server string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	delete(b.overrides, server)

	return nil
}

// Get returns a server's override.
//
// Parameters:
//   - server: the server's name.
//
// Returns:
//   - *control.Override: the override, or nil.
func (b *book) Get(server string) *control.Override {
	b.mu.Lock()
	defer b.mu.Unlock()

	override, ok := b.overrides[server]
	if !ok {
		return nil
	}

	return &override
}

// Set replaces a server's override after validating it.
//
// Parameters:
//   - ctx: unused.
//   - server: the server's name.
//   - override: the override.
//
// Returns:
//   - error: [control.ErrOverride] for an invalid override.
func (b *book) Set(_ context.Context, server string, override *control.Override) error {
	err := override.Validate()
	if err != nil {
		return err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	b.overrides[server] = *override

	return nil
}

// fixture is an API over a test provider, a temporary store, and one server.
type fixture struct {
	// app is the API.
	app *App

	// provider is the identity provider.
	provider *authtest.Provider

	// history is the store.
	history *store.Store

	// cookies are the browser's cookies, by name.
	cookies map[string]string
}

// Debug discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (discard) Debug(context.Context, string, ...any) {}

// Info discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (discard) Info(context.Context, string, ...any) {}

// Warn discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (discard) Warn(context.Context, string, ...any) {}

// newFixture returns an API whose one server, "r730xd", has ticked once.
//
// Parameters:
//
//   - t: the test.
//
//   - options: changes to the dependencies, made before the server is
//     built, such as a failing mock.
//
// Returns:
//   - *fixture: the fixture.
func newFixture(t *testing.T, options ...func(*Deps)) *fixture {
	t.Helper()

	provider := authtest.New(t)

	history, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, history.Close()) })

	public, err := url.Parse(siteURL)
	require.NoError(t, err)

	roles := access.New(access.Config{Store: history, Now: time.Now, Log: discard{}})
	hub := live.New([]live.Server{{Name: "r730xd", IntervalSeconds: 10, Observe: false}})
	hub.Record("r730xd", &control.Sample{
		Time: time.Unix(1000, 0), Mode: control.ModeManual, Sent: true,
		Command:  control.Command{Reason: "", Mode: control.ModeManual, Percent: 12, Send: true},
		Decision: control.Decision{Reason: "", ControlTemp: 56, Percent: 11, Handoff: false},
	})

	deps := Deps{
		Auth: auth.New(auth.Config{
			Web:         auth.Client{Issuer: provider.Issuer(), ID: webID, Secret: "secret"},
			RedirectURL: siteURL + "/auth/callback",
			CLI:         []auth.Client{{Issuer: provider.Issuer(), ID: cliID, Secret: ""}},
			Roles: auth.Roles{
				Admins: []string{"admins"}, Operators: []string{"operators"}, Viewers: []string{"viewers"},
			},
		}),
		History: history, Overrides: overrides.New(overrides.Config{
			Book: &book{overrides: make(map[string]control.Override), mu: sync.Mutex{}}, Audit: history,
			Log: discard{}, Now: time.Now,
		}),
		Users: users.New(users.Config{
			Access: roles, Store: history, Now: time.Now, Log: discard{}, SessionLifetime: SessionLifetime,
		}),
		Access: roles,
		Dashboards: dashboards.New(dashboards.Config{
			Store: history, Access: roles, Now: time.Now, Log: discard{}, Servers: []string{"r730xd"},
		}),
		Charts: charts.New(charts.Config{
			Store: history, Access: roles, Now: time.Now, RawRetention: 14 * 24 * time.Hour,
		}),
		Sessions: store.NewSessions(history), Log: discard{}, Live: hub,
		Configs: map[string]control.Config{"r730xd": {
			Name: "r730xd", Limits: control.Limits{MinPercent: 10, MaxPercent: 100},
			Policy: control.Policy{HandoffControlTemp: 75},
		}},
		PublicURL: public, TrustedProxies: nil,
	}

	for _, option := range options {
		option(&deps)
	}

	return &fixture{
		app: New(deps), provider: provider, history: history, cookies: make(map[string]string),
	}
}

// do sends a request with the browser's cookies, keeping any it sets.
//
// Parameters:
//   - t: the test.
//   - method: the method.
//   - target: the path and query.
//   - header: extra headers, or nil.
//
// Returns:
//   - reply: the response's status and headers.
//   - string: its body.
func (f *fixture) do(t *testing.T, method, target string, header http.Header) (reply, string) {
	t.Helper()

	request := httptest.NewRequestWithContext(t.Context(), method, siteURL+target, http.NoBody)
	maps.Copy(request.Header, header)

	for name, value := range f.cookies {
		request.AddCookie(&http.Cookie{Name: name, Value: value}) //nolint:exhaustruct // A request cookie.
	}

	response, err := f.app.app.Test(request, fiber.TestConfig{Timeout: 10 * time.Second})
	require.NoError(t, err)

	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	for _, cookie := range response.Cookies() {
		if cookie.MaxAge < 0 || cookie.Value == "" {
			delete(f.cookies, cookie.Name)
		} else {
			f.cookies[cookie.Name] = cookie.Value
		}
	}

	return reply{Header: response.Header, StatusCode: response.StatusCode}, string(body)
}

// bearer returns an Authorization header with a command-line token.
//
// Parameters:
//   - t: the test.
//   - groups: the user's groups.
//
// Returns:
//   - http.Header: the header.
func (f *fixture) bearer(t *testing.T, groups ...string) http.Header {
	t.Helper()

	f.register(t, "cli-user")

	token := f.provider.Sign(t, map[string]any{
		"sub": "cli-user", "aud": cliID, "name": "CLI", "groups": groups, "sid": "cli-session",
	})

	return http.Header{"Authorization": {"Bearer " + token}}
}

// register records a user as a browser sign-in would, so their command-line
// tokens are accepted.
//
// Parameters:
//   - t: the test.
//   - subject: the user.
func (f *fixture) register(t *testing.T, subject string) {
	t.Helper()

	_, _, err := f.history.SeeUser(t.Context(),
		store.Sighting{Subject: subject, Name: subject, Email: "", GroupRole: ""}, time.Now())
	require.NoError(t, err)
}

// signIn signs the browser in through the provider as a member of groups.
//
// Parameters:
//   - t: the test.
//   - next: the path to land on.
//   - groups: the user's groups.
//
// Returns:
//   - reply: the callback's response.
func (f *fixture) signIn(t *testing.T, next string, groups ...string) reply {
	t.Helper()

	login, _ := f.do(t, http.MethodGet, "/auth/login?next="+url.QueryEscape(next), nil)
	require.Equal(t, http.StatusSeeOther, login.StatusCode)

	state, code := f.provider.Authorize(t, login.Header.Get("Location"), map[string]any{
		"sub": "web-user", "aud": webID, "name": "Nick", "groups": groups,
	})

	callback, _ := f.do(t, http.MethodGet, "/auth/callback?state="+url.QueryEscape(state)+"&code="+code, nil)

	return callback
}

// decode reads a JSON body.
//
// Parameters:
//   - t: the test.
//   - body: the body.
//   - value: where to decode it.
func decode(t *testing.T, body string, value any) {
	t.Helper()

	require.NoError(t, json.Unmarshal([]byte(body), value))
}

// TestSignedOut covers every API route refusing a request without a user.
func TestSignedOut(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	for _, path := range []string{"/api/v1/me", "/api/v1/servers", "/api/v1/audit", "/api/v1/events"} {
		response, body := fix.do(t, http.MethodGet, path, nil)
		assert.Equal(t, http.StatusUnauthorized, response.StatusCode, path)
		assert.JSONEq(t, `{"error":"sign in first"}`, body)
	}
}

// TestBrowserSession covers signing in, the session it starts, the CSRF
// token a change needs, and signing out. Both are audited.
func TestBrowserSession(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	login, _ := fix.do(t, http.MethodGet, "/auth/login", nil)
	before := fix.cookies[sessionCookie]
	require.NotEmpty(t, before)

	state, code := fix.provider.Authorize(t, login.Header.Get("Location"), map[string]any{
		"sub": "web-user", "aud": webID, "name": "Nick", "groups": []string{"admins"},
	})
	callback, _ := fix.do(t, http.MethodGet, "/auth/callback?state="+state+"&code="+code, nil)
	require.Equal(t, http.StatusSeeOther, callback.StatusCode)
	assert.Equal(t, defaultNext, callback.Header.Get("Location"))
	assert.NotEqual(t, before, fix.cookies[sessionCookie], "the session ID changes at sign-in")

	response, body := fix.do(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, response.StatusCode, body)

	var me rest.Me

	decode(t, body, &me)
	assert.Equal(t, "web-user", me.User.Subject)
	assert.Equal(t, auth.RoleAdmin, me.User.Role)
	require.NotEmpty(t, me.CSRFToken)

	refused, _ := fix.do(t, http.MethodPost, "/auth/logout", http.Header{"Origin": {siteURL}})
	assert.Equal(t, http.StatusForbidden, refused.StatusCode, "a change without its CSRF token is refused")

	loggedOut, _ := fix.do(t, http.MethodPost, "/auth/logout",
		http.Header{"Origin": {siteURL}, csrfHeader: {me.CSRFToken}})
	assert.Equal(t, http.StatusNoContent, loggedOut.StatusCode)

	after, _ := fix.do(t, http.MethodGet, "/api/v1/me", nil)
	assert.Equal(t, http.StatusUnauthorized, after.StatusCode)

	events, err := fix.history.Events(t.Context(), 10)
	require.NoError(t, err)

	actions := make([]string, 0, len(events))
	for _, event := range events {
		actions = append(actions, event.Action)
		assert.Equal(t, "web-user", event.Actor)
	}

	assert.Equal(t, []string{actionSignOut, "login-revoked", actionSignIn, "user-created"}, actions)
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

// TestSignInFails covers callbacks that fail: no sign-in in progress, a
// forged state, a provider error, and a user in no group.
func TestSignInFails(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	response, _ := fix.do(t, http.MethodGet, "/auth/callback?state=x&code=y", nil)
	assert.Equal(t, http.StatusBadRequest, response.StatusCode)

	fix.do(t, http.MethodGet, "/auth/login", nil)
	response, _ = fix.do(t, http.MethodGet, "/auth/callback?state=forged&code=y", nil)
	assert.Equal(t, http.StatusUnauthorized, response.StatusCode)

	fix.do(t, http.MethodGet, "/auth/login", nil)
	response, _ = fix.do(t, http.MethodGet, "/auth/callback?error=access_denied", nil)
	assert.Equal(t, http.StatusUnauthorized, response.StatusCode)

	response = fix.signIn(t, "/", "nobody")
	assert.Equal(t, http.StatusForbidden, response.StatusCode)
}

// TestProviderDown covers sign-in while the identity provider is down.
func TestProviderDown(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.provider.SetDown(true)

	response, body := fix.do(t, http.MethodGet, "/auth/login", nil)
	assert.Equal(t, http.StatusServiceUnavailable, response.StatusCode)
	assert.JSONEq(t, `{"error":"identity provider unavailable"}`, body)
}

// TestBearer covers command-line tokens: roles, no session or CSRF token
// needed, and a failed token never falling back to the session.
func TestBearer(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	response, body := fix.do(t, http.MethodGet, "/api/v1/me", fix.bearer(t, "viewers"))
	require.Equal(t, http.StatusOK, response.StatusCode, body)
	var me rest.Me

	decode(t, body, &me)
	assert.Equal(t, "cli-user", me.User.Subject)
	assert.Equal(t, auth.RoleViewer, me.User.Role)
	assert.Equal(t, users.ViaCLI, me.Via)
	assert.Empty(t, me.CSRFToken)
	assert.Empty(t, fix.cookies, "a bearer request starts no session")

	response, _ = fix.do(t, http.MethodGet, "/api/v1/audit", fix.bearer(t, "viewers"))
	assert.Equal(t, http.StatusForbidden, response.StatusCode, "a viewer may not read the audit log")

	response, body = fix.do(t, http.MethodGet, "/api/v1/audit", fix.bearer(t, "admins"))
	assert.Equal(t, http.StatusOK, response.StatusCode, body)

	response, _ = fix.do(t, http.MethodGet, "/api/v1/me", fix.bearer(t, "nobody"))
	assert.Equal(t, http.StatusForbidden, response.StatusCode)

	fix.signIn(t, "/", "admins")

	for _, header := range []string{"Bearer forged", "Basic dXNlcjpwYXNz", "Bearer"} {
		response, _ = fix.do(t, http.MethodGet, "/api/v1/me", http.Header{"Authorization": {header}})
		assert.Equal(t, http.StatusUnauthorized, response.StatusCode, "%s does not fall back to the session", header)
	}
}

// TestServers covers the servers' status and history.
func TestServers(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	viewer := fix.bearer(t, "viewers")

	response, body := fix.do(t, http.MethodGet, "/api/v1/servers", viewer)
	require.Equal(t, http.StatusOK, response.StatusCode, body)

	var statuses []rest.ServerStatus

	decode(t, body, &statuses)
	require.Len(t, statuses, 1)
	require.NotNil(t, statuses[0].Latest)
	assert.Equal(t, control.ModeManual, statuses[0].Latest.Mode)
	require.NotNil(t, statuses[0].Latest.CommandPercent)
	assert.Equal(t, uint8(12), *statuses[0].Latest.CommandPercent)

	response, _ = fix.do(t, http.MethodGet, "/api/v1/servers/r730xd", viewer)
	assert.Equal(t, http.StatusOK, response.StatusCode)

	response, _ = fix.do(t, http.MethodGet, "/api/v1/servers/r720", viewer)
	assert.Equal(t, http.StatusNotFound, response.StatusCode)

	admin := fix.bearer(t, "admins")

	response, body = fix.do(t, http.MethodGet,
		"/api/v1/servers/r730xd/history?from=2026-01-01T00:00:00Z&to=2026-01-03T00:00:00Z", admin)
	require.Equal(t, http.StatusOK, response.StatusCode, body)

	var page rest.HistoryPage

	decode(t, body, &page)
	assert.Equal(t, "5m", page.Resolution, "two days default to summaries")
	assert.Empty(t, page.Points)

	for _, query := range []string{"from=yesterday", "from=2026-01-02T00:00:00Z&to=2026-01-01T00:00:00Z", "resolution=1m"} {
		response, _ = fix.do(t, http.MethodGet, "/api/v1/servers/r730xd/history?"+query, viewer)
		assert.Equal(t, http.StatusBadRequest, response.StatusCode, query)
	}

	response, _ = fix.do(t, http.MethodGet, "/api/v1/servers/r720/history", viewer)
	assert.Equal(t, http.StatusNotFound, response.StatusCode)
}

// TestHostAndHeaders covers a request for another host being refused, and
// the security headers on every response.
func TestHostAndHeaders(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://rebound.example/api/v1/me",
		http.NoBody)

	response, err := fix.app.app.Test(request)
	require.NoError(t, err)

	defer response.Body.Close()

	assert.Equal(t, http.StatusForbidden, response.StatusCode)

	ok, _ := fix.do(t, http.MethodGet, "/api/v1/me", nil)
	assert.Equal(t, contentSecurityPolicy, ok.Header.Get("Content-Security-Policy"))
	assert.NotEmpty(t, ok.Header.Get("X-Request-ID"))
}

// TestPanicRecovered covers a handler that panics: the client gets a bare
// 500, and the server goes on serving.
func TestPanicRecovered(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.app.app.Get("/panic", func(fiber.Ctx) error { panic("handler bug") })

	response, body := fix.do(t, http.MethodGet, "/panic", nil)
	assert.Equal(t, http.StatusInternalServerError, response.StatusCode)
	assert.JSONEq(t, `{"error":"internal error"}`, body)
	assert.NotContains(t, body, "handler bug")

	response, _ = fix.do(t, http.MethodGet, "/api/v1/me", fix.bearer(t, "viewers"))
	assert.Equal(t, http.StatusOK, response.StatusCode)
}

// TestSafeNext covers the paths sign-in may land on.
func TestSafeNext(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "/x?y=1", safeNext("/x?y=1"))

	for _, next := range []string{"", "x", "//x", "/\\x", "https://x", "/x\r\nLocation: y", "/%zz"} {
		assert.Equal(t, defaultNext, safeNext(next), "%q", next)
	}

	assert.True(t, strings.HasPrefix(defaultNext, "/"))
}
