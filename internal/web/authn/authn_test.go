// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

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
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/csrf"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/auth/authtest"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// Client IDs and the site's URL.
const (
	// webID is the web client's ID.
	webID = "gpsu-web"

	// cliID is the command-line client's ID.
	cliID = "gpsu-cli"

	// siteURL is gpsu's public URL.
	siteURL = "http://gpsu.example"
)

// discard drops log messages.
type discard struct{}

// whoami is what the test routes answer: who the request comes from.
type whoami struct {
	// Subject is the caller's subject.
	Subject string `json:"subject"`

	// Role is the caller's role.
	Role auth.Role `json:"role"`

	// Via is how the caller signed in.
	Via users.Via `json:"via"`

	// CSRFToken is the session's CSRF token.
	CSRFToken string `json:"csrfToken"`
}

// reply is a response whose body is already read and closed.
type reply struct {
	// Header are the response's headers.
	Header http.Header

	// cookies are the cookies it sets.
	cookies []*http.Cookie

	// StatusCode is the status code.
	StatusCode int
}

// localParts are the services that sign users in to local accounts.
type localParts struct {
	// local signs users in with a password.
	local Local

	// owner sets up gpsu's owner, or is nil.
	owner Owner

	// factors adds authenticator apps, or is nil.
	factors Factors
}

// fixture is authentication on a bare server. It has the sign-in routes and a
// page behind SignedIn. It also has an API route and a change behind
// Authenticate.
type fixture struct {
	// app serves the routes.
	app *fiber.App

	// provider is the identity provider.
	provider *authtest.Provider

	// live is the authenticator sign-in uses, or nil without a provider.
	live *auth.Live

	// store keeps the users, logins, sessions, and audit log.
	store *store.Store

	// users decides who gets in.
	users *users.Service

	// cookies are the browser's cookies by name.
	cookies map[string]string

	// authn is the authentication under test.
	authn *Authn
}

// Debug discards a message.
func (discard) Debug(context.Context, string, ...any) {}

// Info discards a message.
func (discard) Info(context.Context, string, ...any) {}

// Warn discards a message.
func (discard) Warn(context.Context, string, ...any) {}

// newFixture returns a fixture whose public URL is siteURL.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *fixture: the fixture.
func newFixture(t *testing.T) *fixture {
	t.Helper()

	return newFixtureAt(t, siteURL)
}

// newFixtureAt returns a fixture at a public URL. It has the identity
// provider and no local accounts.
//
// Parameters:
//   - t: the test.
//   - site: the public URL.
//
// Returns:
//   - *fixture: the fixture.
func newFixtureAt(t *testing.T, site string) *fixture {
	t.Helper()

	return newFixtureWith(t, site, true, nil)
}

// newFixtureWith returns a fixture at a public URL.
//
// Parameters:
//   - t: the test.
//   - site: the public URL.
//   - withProvider: whether browsers may sign in through the provider.
//   - local: makes the local accounts over the fixture's store, or is nil
//     without them.
//
// Returns:
//   - *fixture: the fixture.
func newFixtureWith(t *testing.T, site string, withProvider bool, local func(*store.Store) Local) *fixture {
	t.Helper()

	if local == nil {
		return newFixtureLocal(t, site, withProvider, nil)
	}

	return newFixtureLocal(t, site, withProvider, func(database *store.Store) localParts {
		return localParts{local: local(database), owner: nil, factors: nil}
	})
}

// newFixtureLocal returns the handlers like [newFixtureWith] with every
// service of local sign-in.
//
// Parameters:
//   - t: the test.
//   - site: the public URL.
//   - withProvider: whether to sign in through the identity provider.
//   - build: builds local sign-in over the store, or is nil without it.
//
// Returns:
//   - *fixture: the fixture.
func newFixtureLocal(
	t *testing.T, site string, withProvider bool, build func(*store.Store) localParts,
) *fixture {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	public, err := url.Parse(site)
	require.NoError(t, err)

	provider := authtest.New(t)
	roles := access.New(access.Config{Store: database, Now: time.Now, Log: discard{}})
	service := users.New(users.Config{
		Access: roles, Store: database, Now: time.Now, Log: discard{},
		Limits: signin.New(signin.Config{Store: database, Log: nil, Now: nil}),
	})

	var (
		authenticator Authenticator
		live          *auth.Live
	)

	if withProvider {
		live = auth.NewLive()
		live.Set(providerConfig(provider, site))
		authenticator = live
	}

	var parts localParts
	if build != nil {
		parts = build(database)
	}

	signIn := New(Deps{
		Auth: authenticator, Local: parts.local, Owner: parts.owner, Factors: parts.factors, Users: service,
		Audit:    database,
		Sessions: store.NewSessions(database), Log: discard{}, PublicURL: public,
	})

	app := fiber.New()
	signIn.Register(app.Group("/auth"))

	answer := func(c fiber.Ctx) error {
		caller := authz.CallerOf(c)

		return c.JSON(whoami{
			Subject: caller.User.Subject, Role: caller.User.Role, Via: caller.Via,
			CSRFToken: csrf.TokenFromContext(c),
		})
	}

	app.Get("/api/me", signIn.Sessions(), signIn.Forgery(), signIn.Authenticate, answer)
	app.Post("/api/change", signIn.Sessions(), signIn.Forgery(), signIn.Authenticate, answer)
	app.Get("/page", signIn.Sessions(), signIn.Forgery(), signIn.SignedIn, answer)
	app.Post("/page", signIn.Sessions(), signIn.Forgery(), signIn.SignedIn, answer)

	return &fixture{
		app: app, provider: provider, live: live, store: database, users: service, cookies: make(map[string]string),
		authn: signIn,
	}
}

// providerConfig returns the test provider's configuration.
//
// Parameters:
//   - provider: the provider.
//   - site: the public URL.
//
// Returns:
//   - *auth.Config: the configuration.
func providerConfig(provider *authtest.Provider, site string) *auth.Config {
	return &auth.Config{
		Name:        "",
		Web:         auth.Client{Issuer: provider.Issuer(), ID: webID, Secret: "secret"},
		RedirectURL: site + "/auth/callback",
		CLI:         []auth.Client{{Issuer: provider.Issuer(), ID: cliID, Secret: ""}},
		Roles: auth.Roles{
			Admins: []string{"admins"}, Operators: []string{"operators"}, Viewers: []string{"viewers"},
		},
	}
}

// do sends a request with the browser's cookies. It keeps any it sets.
//
// Parameters:
//   - t: the test.
//   - method: the method.
//   - target: the path and query.
//   - header: extra headers, or nil.
//   - form: a form to post, or nil.
//
// Returns:
//   - reply: the response.
//   - string: its body.
func (f *fixture) do(t *testing.T, method, target string, header http.Header, form url.Values) (reply, string) {
	t.Helper()

	var body io.Reader = http.NoBody
	if form != nil {
		body = strings.NewReader(form.Encode())
	}

	request := httptest.NewRequestWithContext(t.Context(), method, siteURL+target, body)
	maps.Copy(request.Header, header)

	if form != nil {
		request.Header.Set("Content-Type", fiber.MIMEApplicationForm)
	}

	for name, value := range f.cookies {
		request.AddCookie(&http.Cookie{Name: name, Value: value}) //nolint:exhaustruct // A request cookie.
	}

	response, err := f.app.Test(request, fiber.TestConfig{Timeout: 10 * time.Second})
	require.NoError(t, err)

	defer response.Body.Close()

	read, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	for _, cookie := range response.Cookies() {
		f.cookies[cookie.Name] = cookie.Value
	}

	return reply{Header: response.Header, cookies: response.Cookies(), StatusCode: response.StatusCode}, string(read)
}

// signIn signs a browser in with groups. The browser lands on next.
//
// Parameters:
//   - t: the test.
//   - next: where to land.
//   - groups: the user's groups.
//
// Returns:
//   - reply: the callback's response.
func (f *fixture) signIn(t *testing.T, next string, groups ...string) reply {
	t.Helper()

	login, _ := f.do(t, http.MethodGet, "/auth/login?next="+url.QueryEscape(next), nil, nil)
	require.Equal(t, http.StatusSeeOther, login.StatusCode)

	state, code := f.provider.Authorize(t, login.Header.Get("Location"), map[string]any{
		"sub": "web-user", "aud": webID, "name": "Nick", "groups": groups,
	})

	callback, _ := f.do(t, http.MethodGet, "/auth/callback?state="+url.QueryEscape(state)+"&code="+code, nil, nil)

	return callback
}

// me returns who the browser is signed in as.
//
// Parameters:
//   - t: the test.
//   - header: extra headers, or nil.
//
// Returns:
//   - int: the status code.
//   - whoami: the caller.
func (f *fixture) me(t *testing.T, header http.Header) (int, whoami) {
	t.Helper()

	response, body := f.do(t, http.MethodGet, "/api/me", header, nil)

	var caller whoami
	if response.StatusCode == http.StatusOK {
		require.NoError(t, json.Unmarshal([]byte(body), &caller))
	}

	return response.StatusCode, caller
}

// bearer returns a command-line token's header for groups.
//
// Parameters:
//   - t: the test.
//   - subject: the user.
//   - groups: the user's groups.
//
// Returns:
//   - http.Header: the header.
func (f *fixture) bearer(t *testing.T, subject string, groups ...string) http.Header {
	t.Helper()

	token := f.provider.Sign(t, map[string]any{
		"sub": subject, "aud": cliID, "name": "CLI", "groups": groups, "sid": "cli-session",
	})

	return http.Header{"Authorization": {"Bearer " + token}}
}

// TestSecureCookies covers the session cookie. It is secure only when gpsu is
// reached over HTTPS. Scripts can never read it.
func TestSecureCookies(t *testing.T) {
	t.Parallel()

	for site, secure := range map[string]bool{siteURL: false, "https://gpsu.example": true} {
		fix := newFixtureAt(t, site)

		response, _ := fix.do(t, http.MethodGet, "/auth/login", nil, nil)

		for _, cookie := range response.Cookies() {
			if cookie.Name == sessionCookie {
				assert.Equal(t, secure, cookie.Secure, site)
				assert.True(t, cookie.HttpOnly, site)
			}
		}
	}
}

// Cookies returns the cookies a reply sets.
//
// Returns:
//   - []*http.Cookie: the cookies.
func (r reply) Cookies() []*http.Cookie {
	return r.cookies
}

// TestTooManySignIns covers a client over the sign-in limit. A refused form
// leads back to its page. A refused callback from the identity provider
// leads to sign in, since its code was already used. A script reads the same
// message either way.
func TestTooManySignIns(t *testing.T) {
	t.Parallel()

	assert.Same(t, errTooManySignIns, explain(t, http.MethodPost, tooManySignIns))
	assert.Same(t, errTooManyCallbacks, explain(t, http.MethodGet, tooManySignIns))
	assert.Equal(t, errTooManySignIns.Error(), errTooManyCallbacks.Error())
	assert.Equal(t, layout.SignInPath, errTooManyCallbacks.Page.Link)
}

// explain runs an explanation of a refused request for a form posted from a
// server's page.
//
// Parameters:
//   - t: the test.
//   - method: the request's method.
//   - explanation: explains the refusal.
//
// Returns:
//   - error: what the explanation returned.
func explain(t *testing.T, method string, explanation func(fiber.Ctx) error) error {
	t.Helper()

	var explained error

	app := fiber.New()
	app.Add([]string{method}, "/", func(c fiber.Ctx) error {
		explained = explanation(c)

		return c.SendStatus(fiber.StatusNoContent)
	})

	request := httptest.NewRequestWithContext(t.Context(), method, siteURL+"/",
		strings.NewReader(url.Values{}.Encode()))
	request.Header.Set("Content-Type", fiber.MIMEApplicationForm)
	request.Header.Set("Referer", siteURL+"/servers/r730xd")

	response, err := app.Test(request, fiber.TestConfig{Timeout: 10 * time.Second})
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())

	return explained
}
