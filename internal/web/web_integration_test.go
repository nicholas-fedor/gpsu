// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"html"
	"io"
	"maps"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/auth/authtest"
	"github.com/nicholas-fedor/gpsu/internal/backup"
	"github.com/nicholas-fedor/gpsu/internal/charts"
	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/client/login"
	"github.com/nicholas-fedor/gpsu/internal/client/mode"
	statusClient "github.com/nicholas-fedor/gpsu/internal/client/status"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/overrides"
	"github.com/nicholas-fedor/gpsu/internal/retention"
	"github.com/nicholas-fedor/gpsu/internal/revisions"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/status"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/theme"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// Client IDs.
const (
	// webID is the web client's ID.
	webID = "gpsu-web"

	// cliID is the command-line client's ID.
	cliID = "gpsu-cli"
)

// discard drops log messages.
type discard struct{}

// book keeps overrides in memory in place of the daemon's controllers.
type book struct {
	// overrides are the overrides by server.
	overrides map[string]control.Override

	// mu guards overrides.
	mu sync.Mutex
}

// configuredCurves are each server's configured curve by name.
type configuredCurves map[string]curve.Curve

// Configured returns a server's configured curve.
//
// Parameters:
//   - server: the server's name.
//
// Returns:
//   - curve.Curve: the curve.
//   - bool: false for an unknown server.
func (c configuredCurves) Configured(server string) (curve.Curve, bool) {
	found, ok := c[server]

	return found, ok
}

// Names returns every server's name in order.
//
// Returns:
//   - []string: the names.
func (c configuredCurves) Names() []string {
	return slices.Sorted(maps.Keys(c))
}

// running records the curve each server runs in place of the daemon's
// controllers.
type running struct {
	// curves are each server's curve, or nil for the configured one.
	curves map[string]curve.Curve

	// mu guards curves.
	mu sync.Mutex
}

// site is the web server listening on loopback. It runs over a real store
// and services.
type site struct {
	// app is the server.
	app *web.App

	// provider is the identity provider.
	provider *authtest.Provider

	// store is the database.
	store *store.Store

	// hub is the live state.
	hub *live.Hub

	// book keeps the overrides.
	book *book

	// running is the curve each server runs.
	running *running

	// base is the server's URL.
	base string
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

// browser is one user's browser or command-line client.
type browser struct {
	// site is the site it talks to.
	site *site

	// client keeps its cookies and never follows redirects.
	client *http.Client

	// subject is its user.
	subject string
}

// Debug discards a message.
func (discard) Debug(context.Context, string, ...any) {}

// Info discards a message.
func (discard) Info(context.Context, string, ...any) {}

// Warn discards a message.
func (discard) Warn(context.Context, string, ...any) {}

// SetCurve records the curve a server runs.
//
// Parameters:
//   - server: the server.
//   - replacement: the curve, or nil for the configured one.
//
// Returns:
//   - error: nil.
func (r *running) SetCurve(server string, replacement curve.Curve) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.curves[server] = replacement

	return nil
}

// runs returns the curve a server runs.
//
// Parameters:
//   - server: the server.
//
// Returns:
//   - curve.Curve: the curve, or nil for the configured one.
func (r *running) runs(server string) curve.Curve {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.curves[server]
}

// Clear ends a server's override.
//
// Parameters:
//   - server: the server.
//
// Returns:
//   - error: nil.
func (b *book) Clear(_ context.Context, server string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	delete(b.overrides, server)

	return nil
}

// Get returns a server's override.
//
// Parameters:
//   - server: the server.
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

// Set replaces a server's override.
//
// Parameters:
//   - server: the server.
//   - override: the override.
//
// Returns:
//   - error: [control.ErrOverride] for an invalid one.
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

// newSite starts the web server on loopback for r730xd. It shuts the server
// down when the test ends.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *site: the site.
func newSite(t *testing.T) *site {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	base := "http://" + listener.Addr().String()
	public, err := url.Parse(base)
	require.NoError(t, err)

	provider := authtest.New(t)
	roles := access.New(access.Config{Store: database, Now: time.Now, Log: discard{}})
	choices := defaults.New(defaults.Config{Store: database, Now: time.Now, Log: discard{}})
	hub := live.New([]live.Server{{Name: "r730xd", IntervalSeconds: 10, Observe: false}})
	kept := &book{overrides: make(map[string]control.Override), mu: sync.Mutex{}}
	runs := &running{curves: map[string]curve.Curve{}, mu: sync.Mutex{}}
	chosen := revisions.New(revisions.Config{
		Store: database, Apply: runs, Now: time.Now, Log: discard{},
		Servers: configuredCurves{"r730xd": {{Temp: 40, Percent: 10}, {Temp: 70, Percent: 60}}},
	})

	tracker := status.NewTracker(time.Now)
	tracker.Watch("r730xd", 10*time.Second)
	plans := backup.NewPlanner(backup.PlannerConfig{Store: database, Audit: database, Log: discard{}, Now: time.Now})
	retained := retention.New(retention.Config{Store: database, Log: discard{}, Now: time.Now})

	app := web.New(&web.Deps{
		Access: roles,
		Auth: auth.New(auth.Config{
			Web:         auth.Client{Issuer: provider.Issuer(), ID: webID, Secret: "secret"},
			RedirectURL: base + "/auth/callback",
			CLI:         []auth.Client{{Issuer: provider.Issuer(), ID: cliID, Secret: ""}},
			Roles: auth.Roles{
				Admins: []string{"admins"}, Operators: []string{"operators"}, Viewers: []string{"viewers"},
			},
		}),
		Charts: charts.New(charts.Config{
			Store: database, Access: roles, Now: time.Now, Retention: retained,
		}),
		Dashboards: dashboards.New(dashboards.Config{
			Store: database, Access: roles, Now: time.Now, Log: discard{}, Servers: func() []string { return []string{"r730xd"} },
		}),
		History: database,
		Overrides: overrides.New(overrides.Config{
			Book: kept, Bounds: choices, Audit: database, Log: discard{}, Now: time.Now,
		}),
		Defaults: choices, Curves: chosen,
		Users: users.New(users.Config{
			Access: roles, Store: database, Now: time.Now, Log: discard{},
			Limits: signin.New(signin.Config{Store: database, Log: discard{}, Now: nil}),
		}),
		Sessions: store.NewSessions(database), Log: discard{}, Live: hub,
		Themes: theme.New(theme.Config{Store: database, Log: discard{}, Now: time.Now}),
		Status: status.New(status.Config{
			Tracker: tracker, Database: database, Now: time.Now, Retention: retained,
			Servers: func() []status.Server { return []status.Server{{Name: "r730xd", Address: "192.0.2.120"}} },
			Info: status.Info{
				Version: "test", Driver: "sqlite", Startup: []config.Setting{{Name: "GPSU_LISTEN", Value: ":8080"}},
			},
		}),
		Configs: control.Configs{"r730xd": {
			Name: "r730xd", Limits: control.Limits{MinPercent: 10, MaxPercent: 100},
			Policy: control.Policy{HandoffControlTemp: 75},
		}},
		Backups: backup.New(backup.Config{
			Store: database, Audit: database, Log: discard{}, Now: time.Now, Dir: t.TempDir(), Version: "test",
			Plans: plans, Caches: []backup.Cache{roles, choices, chosen, plans, retained},
		}),
		BackupPlans: plans, Retention: retained,
		PublicURL: public, TrustedProxies: nil,
	})

	served := make(chan error, 1)

	go func() { served <- app.Serve(listener) }()

	t.Cleanup(func() {
		hub.Close()
		assert.NoError(t, app.Shutdown())
		assert.NoError(t, <-served)
	})

	return &site{app: app, provider: provider, store: database, hub: hub, book: kept, running: runs, base: base}
}

// browserFor returns a new browser for a user.
//
// Parameters:
//   - t: the test.
//   - subject: the user.
//
// Returns:
//   - *browser: the browser.
func (s *site) browserFor(t *testing.T, subject string) *browser {
	t.Helper()

	jar, err := cookiejar.New(nil)
	require.NoError(t, err)

	return &browser{
		site: s, subject: subject,
		client: &http.Client{ //nolint:exhaustruct // The defaults suit the rest.
			Jar:           jar,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Timeout:       10 * time.Second,
		},
	}
}

// signIn signs the browser in with groups.
//
// Parameters:
//   - t: the test.
//   - groups: the user's groups.
//
// Returns:
//   - *browser: the browser, signed in.
func (b *browser) signIn(t *testing.T, groups ...string) *browser {
	t.Helper()

	login, _ := b.send(t, http.MethodGet, "/auth/login", "", nil)
	require.Equal(t, http.StatusSeeOther, login.StatusCode)

	state, code := b.site.provider.Authorize(t, login.Header.Get("Location"), map[string]any{
		"sub": b.subject, "aud": webID, "name": b.subject, "groups": groups,
	})

	callback, body := b.send(t, http.MethodGet, "/auth/callback?state="+url.QueryEscape(state)+"&code="+code, "", nil)
	require.Equal(t, http.StatusSeeOther, callback.StatusCode, body)

	return b
}

// bearer returns a command-line token's header for the browser's user.
//
// Parameters:
//   - t: the test.
//   - groups: the user's groups.
//
// Returns:
//   - http.Header: the header.
func (b *browser) bearer(t *testing.T, groups ...string) http.Header {
	t.Helper()

	token := b.site.provider.Sign(t, map[string]any{
		"sub": b.subject, "aud": cliID, "name": b.subject, "groups": groups, "sid": b.subject + "-cli",
	})

	return http.Header{"Authorization": {"Bearer " + token}}
}

// send makes a request with the browser's cookies.
//
// Parameters:
//   - t: the test.
//   - method: the method.
//   - target: the path and query.
//   - body: a JSON or form body, or "".
//   - header: extra headers, or nil.
//
// Returns:
//   - reply: the response.
//   - string: its body.
func (b *browser) send(t *testing.T, method, target, body string, header http.Header) (reply, string) {
	t.Helper()

	request, err := http.NewRequestWithContext(t.Context(), method, b.site.base+target, strings.NewReader(body))
	require.NoError(t, err)

	request.Header.Set("Content-Type", "application/json")

	maps.Copy(request.Header, header)

	response, err := b.client.Do(request)
	require.NoError(t, err)

	defer response.Body.Close()

	read, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	return reply{Header: response.Header, cookies: response.Cookies(), StatusCode: response.StatusCode}, string(read)
}

// csrf returns the browser's CSRF token.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - string: the token.
func (b *browser) csrf(t *testing.T) string {
	t.Helper()

	response, body := b.send(t, http.MethodGet, "/api/v1/me", "", nil)
	require.Equal(t, http.StatusOK, response.StatusCode, body)

	var me struct {
		CSRFToken string `json:"csrfToken"`
	}

	require.NoError(t, json.Unmarshal([]byte(body), &me))

	return me.CSRFToken
}

// TestIntegrationSignedOut covers a visitor without a session. The API
// refuses them. The pages send them to sign in.
func TestIntegrationSignedOut(t *testing.T) {
	t.Parallel()

	visitor := newSite(t).browserFor(t, "visitor")

	for _, path := range []string{"/api/v1/me", "/api/v1/servers", "/api/v1/audit", "/api/v1/readings?series=1"} {
		response, _ := visitor.send(t, http.MethodGet, path, "", nil)
		assert.Equal(t, http.StatusUnauthorized, response.StatusCode, path)
	}

	response, _ := visitor.send(t, http.MethodGet, "/servers/r730xd", "", nil)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)
	assert.Equal(t, "/auth/login?next=%2Fservers%2Fr730xd", response.Header.Get("Location"))
}

// TestIntegrationOverview covers a browser signing in and landing on the
// Overview. Its server shows in the sidebar. Its assets are reachable.
func TestIntegrationOverview(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	site.hub.Record("r730xd", &control.Sample{
		Time: time.Now(), Mode: control.ModeManual,
		Command: control.Command{Reason: "", Mode: control.ModeManual, Percent: 12, Send: true},
	})

	viewer := site.browserFor(t, "sam").signIn(t, "viewers")

	response, body := viewer.send(t, http.MethodGet, "/", "", nil)
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.Contains(t, body, "<title>Overview · gpsu</title>")
	assert.Contains(t, body, `href="/servers/r730xd"`)
	assert.Contains(t, body, "Curve · 12%")

	start := strings.Index(body, `href="/static/app.`)
	require.Positive(t, start)

	path := body[start+len(`href="`):]
	path = path[:strings.Index(path, `"`)]

	response, _ = viewer.send(t, http.MethodGet, path, "", nil)
	assert.Equal(t, http.StatusOK, response.StatusCode, path)
}

// TestIntegrationAccess covers an admin changing what a role may do: the
// change applies to the role's next request.
func TestIntegrationAccess(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	admin := site.browserFor(t, "nick").signIn(t, "admins").bearer(t, "admins")
	viewer := site.browserFor(t, "sam").signIn(t, "viewers")
	token := `{"name":"ci","duration":"1h"}`

	response, _ := viewer.send(t, http.MethodPost, "/api/v1/users/me/tokens", token, viewer.bearer(t, "viewers"))
	assert.Equal(t, http.StatusForbidden, response.StatusCode, "viewers start without tokens")

	response, body := site.browserFor(t, "nick").send(t, http.MethodPut, "/api/v1/access",
		`{"roles":{"viewer":{"grants":{"createTokens":true}}}}`, admin)
	require.Equal(t, http.StatusOK, response.StatusCode, body)

	response, body = viewer.send(t, http.MethodPost, "/api/v1/users/me/tokens", token, viewer.bearer(t, "viewers"))
	assert.Equal(t, http.StatusCreated, response.StatusCode, body)
}

// TestIntegrationClientStatus covers the status command's client against
// the real server. A personal API token authenticates it. It reads each
// server. A token the server does not know is refused.
func TestIntegrationClientStatus(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	admin := site.browserFor(t, "nick").signIn(t, "admins")

	response, body := admin.send(t, http.MethodPost, "/api/v1/users/me/tokens", `{"name":"cli","duration":"1h"}`,
		admin.bearer(t, "admins"))
	require.Equal(t, http.StatusCreated, response.StatusCode, body)

	var created rest.CreatedToken

	require.NoError(t, json.Unmarshal([]byte(body), &created))

	base, err := url.Parse(site.base)
	require.NoError(t, err)

	report, err := statusClient.New(nil).Report(t.Context(), client.Config{Server: base, Tokens: client.Static(created.Secret)})
	require.NoError(t, err)
	require.Len(t, report.Servers, 1)
	assert.Equal(t, "r730xd", report.Servers[0].Server.Name)

	_, err = statusClient.New(nil).Report(t.Context(), client.Config{Server: base, Tokens: client.Static("gpsu_unknown")})
	require.ErrorIs(t, err, client.ErrUnauthorized)
}

// TestIntegrationClientMode covers the mode command's client against the
// real server. An admin's personal token holds a fixed speed for the
// default duration. Ending it lets the curve back. Handing every server off
// uses the default hand-off.
func TestIntegrationClientMode(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	admin := site.browserFor(t, "nick").signIn(t, "admins")

	response, body := admin.send(t, http.MethodPost, "/api/v1/users/me/tokens", `{"name":"cli","duration":"1h"}`,
		admin.bearer(t, "admins"))
	require.Equal(t, http.StatusCreated, response.StatusCode, body)

	var created rest.CreatedToken

	require.NoError(t, json.Unmarshal([]byte(body), &created))

	base, err := url.Parse(site.base)
	require.NoError(t, err)

	cfg := client.Config{Server: base, Tokens: client.Static(created.Secret)}
	changer := mode.New(nil)
	before := time.Now()

	_, err = changer.Change(t.Context(), cfg, mode.Request{
		Server: "r730xd", Mode: mode.ModeFixed,
		Percent: 40, For: 0,
	})
	require.NoError(t, err)
	require.NotNil(t, site.book.Get("r730xd"))
	assert.WithinDuration(t, before.Add(2*time.Hour), site.book.Get("r730xd").Expires, time.Minute)

	_, err = changer.Change(t.Context(), cfg, mode.Request{Server: "r730xd", Mode: mode.ModeCurve})
	require.NoError(t, err)
	assert.Nil(t, site.book.Get("r730xd"))

	result, err := changer.Change(t.Context(), cfg, mode.Request{Server: "", Mode: mode.ModeIDRAC})
	require.NoError(t, err)
	assert.Equal(t, time.Hour, result.For)
	assert.Equal(t, control.OverrideAuto, site.book.Get("r730xd").Kind)
}

// TestIntegrationReadOnlyHandAll covers a read-only personal token on the
// hand-all route. The operator's role may hand off. Its tokens may only read.
// The token is therefore refused and nothing is handed off.
func TestIntegrationReadOnlyHandAll(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	admin := site.browserFor(t, "nick").signIn(t, "admins").bearer(t, "admins")
	operator := site.browserFor(t, "olive").signIn(t, "operators")

	response, body := site.browserFor(t, "nick").send(t, http.MethodPut, "/api/v1/access",
		`{"roles":{"operator":{"grants":{"createTokens":true}}}}`, admin)
	require.Equal(t, http.StatusOK, response.StatusCode, body)

	response, body = operator.send(t, http.MethodPost, "/api/v1/users/me/tokens", `{"name":"ro","duration":"1h"}`,
		operator.bearer(t, "operators"))
	require.Equal(t, http.StatusCreated, response.StatusCode, body)

	var created rest.CreatedToken

	require.NoError(t, json.Unmarshal([]byte(body), &created))

	response, body = site.browserFor(t, "anyone").send(t, http.MethodPost, "/api/v1/servers/hand-all", "",
		http.Header{"Authorization": {"Bearer " + created.Secret}})
	assert.Equal(t, http.StatusForbidden, response.StatusCode)
	assert.Contains(t, body, "may only read")
	assert.Nil(t, site.book.Get("r730xd"))
}

// prompted is a writer that says when it is first written to.
type prompted struct {
	// written closes on the first write.
	written chan struct{}

	// once closes written once.
	once sync.Once
}

// Write says the prompt was written.
//
// Parameters:
//   - data: the prompt.
//
// Returns:
//   - int: its length.
//   - error: nil.
func (p *prompted) Write(data []byte) (int, error) {
	p.once.Do(func() { close(p.written) })

	return len(data), nil
}

// TestIntegrationLogin covers the login command's device sign-in against
// the real server and provider. The user has signed in with a browser
// before. gpsu requires that. The server names the provider and the client.
// Once the user approves, the server accepts the tokens. The status
// command's client then reads the servers with the kept sign-in.
func TestIntegrationLogin(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	site.browserFor(t, "lena").signIn(t, "operators")

	store := credentials.NewStore(filepath.Join(t.TempDir(), "credentials.json"))

	base, err := url.Parse(site.base)
	require.NoError(t, err)

	prompt := &prompted{written: make(chan struct{}), once: sync.Once{}}
	done := make(chan error, 1)

	go func() {
		session, signInErr := login.New(store, nil).Login(t.Context(), base, prompt)
		assert.Equal(t, auth.RoleOperator, session.Role)

		done <- signInErr
	}()

	<-prompt.written
	site.provider.ApproveDevices(map[string]any{
		"sub": "lena", "aud": cliID, "name": "Lena", "groups": []string{"operators"}, "sid": "lena-cli",
	})
	require.NoError(t, <-done)

	cfg, err := config.ClientSettings{Server: "", Token: ""}.Resolve(store)
	require.NoError(t, err)

	report, err := statusClient.New(nil).Report(t.Context(), cfg)
	require.NoError(t, err)
	assert.Len(t, report.Servers, 1)
}

// TestIntegrationCurves covers a server's curve against the real services.
// An admin saves a revision over the API. It runs at once and shows in the
// history. Rolling back runs the configured curve again. A viewer may
// read the curve but not change it. The server page pins it with the
// session's CSRF token and shows the history.
func TestIntegrationCurves(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	admin := site.browserFor(t, "nick").signIn(t, "admins")
	viewer := site.browserFor(t, "sam").signIn(t, "viewers")
	token := admin.bearer(t, "admins")
	body := `{"curve":[{"temp":45,"percent":10},{"temp":72,"percent":50}],"reason":"quieter"}`

	response, reply := admin.send(t, http.MethodPut, "/api/v1/servers/r730xd/curve", body, token)
	require.Equal(t, http.StatusCreated, response.StatusCode, reply)
	assert.Equal(t, curve.Curve{{Temp: 45, Percent: 10}, {Temp: 72, Percent: 50}}, site.running.runs("r730xd"))

	response, reply = viewer.send(t, http.MethodGet, "/api/v1/servers/r730xd/curve", "", viewer.bearer(t, "viewers"))
	require.Equal(t, http.StatusOK, response.StatusCode, reply)
	assert.Contains(t, reply, `"reason":"quieter"`)

	response, _ = viewer.send(t, http.MethodPut, "/api/v1/servers/r730xd/curve", body, viewer.bearer(t, "viewers"))
	assert.Equal(t, http.StatusForbidden, response.StatusCode)

	response, _ = admin.send(t, http.MethodPost, "/api/v1/servers/r730xd/curve/rollback", `{"revision":0}`, token)
	require.Equal(t, http.StatusNoContent, response.StatusCode)
	assert.Nil(t, site.running.runs("r730xd"))

	formHeader := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}, "Origin": {site.base}}
	response, _ = admin.send(t, http.MethodPost, "/servers/r730xd/curve/pin",
		url.Values{"_csrf": {admin.csrf(t)}}.Encode(), formHeader)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)

	_, reply = admin.send(t, http.MethodGet, "/servers/r730xd", "", nil)
	assert.Contains(t, reply, ">Pinned</span>")
	assert.Contains(t, reply, ">quieter</td>")
}

// TestIntegrationOverride covers an override end to end. It is set over the
// API and shown in the server's status and the audit log. It is set again from
// the server's page only with the session's CSRF token.
func TestIntegrationOverride(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	operator := site.browserFor(t, "olive").signIn(t, "operators")
	cli := operator.bearer(t, "operators")

	response, body := operator.send(t, http.MethodPut, "/api/v1/servers/r730xd/override",
		`{"kind":"fixed","percent":40,"duration":"30m"}`, cli)
	require.Equal(t, http.StatusOK, response.StatusCode, body)

	response, body = operator.send(t, http.MethodGet, "/api/v1/servers/r730xd", "", cli)
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.Contains(t, body, `"actor":"olive"`)

	events, err := site.store.Events(t.Context(), 20)
	require.NoError(t, err)
	assert.Contains(t, actionsOf(events), overrides.ActionSet)

	form := url.Values{"kind": {"fixed"}, "percent": {"50"}, "duration": {"30m"}}
	formHeader := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}, "Origin": {site.base}}

	response, _ = operator.send(t, http.MethodPost, "/servers/r730xd/override", form.Encode(), formHeader)
	assert.Equal(t, http.StatusForbidden, response.StatusCode, "a form without the CSRF token is refused")

	form.Set("_csrf", operator.csrf(t))

	response, _ = operator.send(t, http.MethodPost, "/servers/r730xd/override", form.Encode(), formHeader)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)
	assert.InDelta(t, 50, site.book.Get("r730xd").Percent, 0)
}

// TestIntegrationAccount covers the My account page against the real
// services. Saved preferences change how the page looks. An admin's new token
// works as a bearer token. Signing out everywhere ends the browser's session.
func TestIntegrationAccount(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	admin := site.browserFor(t, "nick").signIn(t, "admins")
	formHeader := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}, "Origin": {site.base}}

	response, body := admin.send(t, http.MethodGet, "/account", "", nil)
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.Contains(t, body, "What you can do")
	assert.Contains(t, body, "This browser")

	csrf := admin.csrf(t)
	form := url.Values{
		"_csrf": {csrf}, "mode": {"dark"}, "darkTheme": {"dracula"}, "temperature": {"celsius"}, "clock": {"24h"},
		"defaultRange": {"24h"},
	}

	response, _ = admin.send(t, http.MethodPost, "/account/preferences", form.Encode(), formHeader)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)

	_, body = admin.send(t, http.MethodGet, "/account?done=preferences", "", nil)
	assert.Contains(t, body, `data-theme="dark"`)
	assert.Contains(t, body, `href="/themes/dracula.css?v=`)
	assert.NotContains(t, body, "gpsu-light.css", "a dark page links only its dark theme")
	assert.Contains(t, body, "Preferences saved.")

	sheet := regexp.MustCompile(`href="(/themes/dracula\.css\?v=[0-9a-f]+)"`).FindStringSubmatch(body)
	require.Len(t, sheet, 2)

	response, body = admin.send(t, http.MethodGet, sheet[1], "", nil)
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.Contains(t, body, "--gpsu-surface: #282A36;")
	assert.Equal(t, "public, max-age=31536000, immutable", response.Header.Get("Cache-Control"))

	response, body = admin.send(t, http.MethodPost, "/account/tokens",
		url.Values{"_csrf": {csrf}, "name": {"cron"}, "lifetime": {"168h0m0s"}}.Encode(), formHeader)
	require.Equal(t, http.StatusOK, response.StatusCode)

	secret := regexp.MustCompile(`value="(gpsu_[^"]+)"`).FindStringSubmatch(body)
	require.Len(t, secret, 2)

	response, _ = admin.send(t, http.MethodGet, "/api/v1/me", "", http.Header{"Authorization": {"Bearer " + secret[1]}})
	assert.Equal(t, http.StatusOK, response.StatusCode, "the new token works")

	response, body = admin.send(t, http.MethodPost, "/account/sign-out", url.Values{"_csrf": {csrf}}.Encode(), formHeader)
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.Contains(t, body, "Signed out")
	assert.Contains(t, body, `href="/themes/gpsu-light.css?v=`, "a page before sign-in takes the site's themes")
	assert.Contains(t, body, `href="/themes/gpsu-dark.css?v=`)

	response, _ = admin.send(t, http.MethodGet, "/account", "", nil)
	assert.Equal(t, http.StatusSeeOther, response.StatusCode, "the browser must sign in again")
}

// TestIntegrationUsers covers an admin managing a user against the real
// services. A role set in gpsu applies to the user's next request. Disabling
// them after a typed confirmation shuts them out. The audit log records both
// changes.
func TestIntegrationUsers(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	admin := site.browserFor(t, "nick").signIn(t, "admins")
	viewer := site.browserFor(t, "sam").signIn(t, "viewers")
	formHeader := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}, "Origin": {site.base}}
	csrf := admin.csrf(t)

	response, body := admin.send(t, http.MethodGet, "/users", "", nil)
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.Contains(t, body, `href="/users/sam"`)

	response, _ = viewer.send(t, http.MethodGet, "/users", "", nil)
	assert.Equal(t, http.StatusForbidden, response.StatusCode)

	response, _ = admin.send(t, http.MethodPost, "/users/sam/role",
		url.Values{"_csrf": {csrf}, "role": {"operator"}}.Encode(), formHeader)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)

	_, body = viewer.send(t, http.MethodGet, "/api/v1/me", "", nil)
	assert.Contains(t, body, `"role":"operator"`)

	_, body = admin.send(t, http.MethodGet, "/users/sam?confirm=disable", "", nil)
	name := regexp.MustCompile(`Type (.+) to confirm`).FindStringSubmatch(body)
	require.Len(t, name, 2)

	response, _ = admin.send(t, http.MethodPost, "/users/sam/disable",
		url.Values{"_csrf": {csrf}, "confirm": {html.UnescapeString(name[1])}}.Encode(), formHeader)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)

	response, _ = viewer.send(t, http.MethodGet, "/api/v1/me", "", nil)
	assert.Equal(t, http.StatusForbidden, response.StatusCode, "a disabled user is shut out")

	response, body = admin.send(t, http.MethodGet, "/audit?action=user-changed", "", nil)
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.Contains(t, body, "Showing 2 of 2 events", "the role change and the disabling")

	response, body = admin.send(t, http.MethodGet, "/audit/export?format=csv&action=user-changed", "", nil)
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.Equal(t, 3, strings.Count(body, "\n"), "a header and two events")
}

// TestIntegrationStatus covers the Status page against the real services.
// Admins see each BMC, the retention, and the startup settings. Others are
// refused.
func TestIntegrationStatus(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	admin := site.browserFor(t, "nick").signIn(t, "admins")
	viewer := site.browserFor(t, "sam").signIn(t, "viewers")

	response, body := admin.send(t, http.MethodGet, "/status", "", nil)
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.Contains(t, body, "192.0.2.120")
	assert.Contains(t, body, "GPSU_LISTEN")
	assert.Contains(t, body, ">Healthy<")
	assert.Contains(t, body, "14 days", "the retention in force")

	response, _ = viewer.send(t, http.MethodGet, "/status", "", nil)
	assert.Equal(t, http.StatusForbidden, response.StatusCode)
}

// TestIntegrationSettings covers the Access settings against the real
// services. A grant saved on the page applies to the role. Resetting drops
// it again.
func TestIntegrationSettings(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	admin := site.browserFor(t, "nick").signIn(t, "admins")
	formHeader := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}, "Origin": {site.base}}
	csrf := admin.csrf(t)
	granted := `name="viewer.buildDashboards" value="on" checked`

	response, body := admin.send(t, http.MethodGet, "/settings/access", "", nil)
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.NotContains(t, body, granted)

	response, _ = admin.send(t, http.MethodPost, "/settings/access", url.Values{
		"_csrf": {csrf}, "viewer.seeSharedDashboards": {"on"}, "viewer.buildDashboards": {"on"}, "viewer.range": {"24h"},
		"operator.range": {"30d"}, "operator.tokens": {"read"}, "dashboards": {"5"}, "widgets": {"12"}, "series": {"8"},
	}.Encode(), formHeader)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)

	_, body = admin.send(t, http.MethodGet, "/settings/access", "", nil)
	assert.Contains(t, body, granted)

	response, _ = admin.send(t, http.MethodPost, "/settings/access/reset", url.Values{"_csrf": {csrf}}.Encode(), formHeader)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)

	_, body = admin.send(t, http.MethodGet, "/settings/access", "", nil)
	assert.NotContains(t, body, granted)
}

// TestIntegrationBackups covers backups on their page against the real
// services and the CSRF guard. A backup made now downloads. The download
// uploads again as a multipart form and opens its review. Restoring it
// first backs up the state it replaces. Restoring its curves removes the
// revision made since.
func TestIntegrationBackups(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	admin := site.browserFor(t, "nick").signIn(t, "admins")
	formHeader := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}, "Origin": {site.base}}
	csrf := admin.csrf(t)
	kept := store.Revision{Server: "r730xd", Author: "nick", Reason: "kept", Curve: curve.Curve{{Temp: 40, Percent: 10}}}
	require.NoError(t, site.store.AddRevision(t.Context(), &kept))

	response, _ := admin.send(t, http.MethodPost, "/settings/backups", url.Values{"_csrf": {csrf}}.Encode(), formHeader)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)

	since := store.Revision{Server: "r730xd", Author: "gpsu", Reason: "since", Curve: kept.Curve}
	require.NoError(t, site.store.AddRevision(t.Context(), &since))

	_, body := admin.send(t, http.MethodGet, "/settings/backups", "", nil)
	made := regexp.MustCompile(`/settings/backups/([^/"]+)/download`).FindStringSubmatch(body)
	require.Len(t, made, 2, body)

	response, file := admin.send(t, http.MethodGet, made[0], "", nil)
	require.Equal(t, http.StatusOK, response.StatusCode)

	var form bytes.Buffer

	writer := multipart.NewWriter(&form)
	require.NoError(t, writer.WriteField("_csrf", csrf))
	part, err := writer.CreateFormFile("file", "gpsu.gpsu")
	require.NoError(t, err)
	_, err = part.Write([]byte(file))
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	response, body = admin.send(t, http.MethodPost, "/settings/backups/upload", form.String(), http.Header{
		"Content-Type": {writer.FormDataContentType()}, "Origin": {site.base},
	})
	require.Equal(t, http.StatusSeeOther, response.StatusCode, body)

	review := response.Header.Get("Location")
	require.Contains(t, review, "-uploaded")

	_, body = admin.send(t, http.MethodGet, review, "", nil)
	assert.Contains(t, body, "Restore the backup from")

	id := strings.TrimPrefix(review, "/settings/backups?restore=")
	response, _ = admin.send(t, http.MethodPost, "/settings/backups/"+id+"/restore", url.Values{
		"_csrf": {csrf}, "users": {"on"}, "settings": {"on"}, "curves": {"on"},
	}.Encode(), formHeader)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)

	revisions, err := site.store.Revisions(t.Context(), "r730xd", 10)
	require.NoError(t, err)
	require.Len(t, revisions, 1, "the revision made since the backup is gone")
	assert.Equal(t, "kept", revisions[0].Reason)

	_, body = admin.send(t, http.MethodGet, "/settings/backups?done=restored", "", nil)
	assert.Contains(t, body, "Before restore")
	assert.Contains(t, body, "Uploaded")
}

// TestIntegrationDefaults covers the defaults against the real services.
// Presets saved on the Defaults page are what the server page offers. The
// longest saved bounds the API. Restoring a backup made before the change
// brings the built-in presets back at once.
func TestIntegrationDefaults(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	admin := site.browserFor(t, "nick").signIn(t, "admins")
	formHeader := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}, "Origin": {site.base}}
	csrf := admin.csrf(t)
	eightHours := `<option value="8h0m0s"`

	response, _ := admin.send(t, http.MethodPost, "/settings/backups", url.Values{"_csrf": {csrf}}.Encode(), formHeader)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)

	_, body := admin.send(t, http.MethodGet, "/settings/backups", "", nil)
	made := regexp.MustCompile(`/settings/backups/([^/"]+)/download`).FindStringSubmatch(body)
	require.Len(t, made, 2, body)

	response, body = admin.send(t, http.MethodPost, "/settings/defaults", url.Values{
		"_csrf": {csrf}, "presets": {"1h0m0s", "4h0m0s"}, "start": {"1h0m0s"}, "longest": {"4h0m0s"}, "handAll": {"1h0m0s"},
		"lifetimes": {"168h0m0s"}, "lifetime": {"168h0m0s"}, "warning": {"72h0m0s"},
	}.Encode(), formHeader)
	require.Equal(t, http.StatusSeeOther, response.StatusCode, body)

	_, body = admin.send(t, http.MethodGet, "/servers/r730xd", "", nil)
	assert.Contains(t, body, `<option value="4h0m0s"`)
	assert.NotContains(t, body, eightHours)

	response, body = admin.send(t, http.MethodPut, "/api/v1/servers/r730xd/override",
		`{"kind":"fixed","percent":40,"duration":"5h"}`, http.Header{"X-Csrf-Token": {csrf}, "Origin": {site.base}})
	assert.Equal(t, http.StatusBadRequest, response.StatusCode, "an override past the longest is refused")
	assert.Contains(t, body, "an override lasts up to 4 hours")

	response, _ = admin.send(t, http.MethodPost, "/settings/backups/"+made[1]+"/restore", url.Values{
		"_csrf": {csrf}, "settings": {"on"},
	}.Encode(), formHeader)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)

	_, body = admin.send(t, http.MethodGet, "/servers/r730xd", "", nil)
	assert.Contains(t, body, eightHours, "the restore drops the cached defaults")
}

// TestIntegrationHandAll covers handing every server to the iDRAC from the
// Overview against the real services. The Overview offers it to an
// operator. The form hands each server off for the default hour.
func TestIntegrationHandAll(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	operator := site.browserFor(t, "olive").signIn(t, "operators")
	formHeader := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}, "Origin": {site.base}}

	_, body := operator.send(t, http.MethodGet, "/", "", nil)
	assert.Contains(t, body, "Hand every server's fans to the iDRAC for 1 hour?")

	before := time.Now()

	response, _ := operator.send(t, http.MethodPost, "/servers/hand-all",
		url.Values{"_csrf": {operator.csrf(t)}}.Encode(), formHeader)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)

	handed := site.book.Get("r730xd")
	require.NotNil(t, handed)
	assert.Equal(t, control.OverrideAuto, handed.Kind)
	assert.Equal(t, "olive", handed.Actor)
	assert.WithinDuration(t, before.Add(time.Hour), handed.Expires, time.Minute)
}

// TestIntegrationEditDashboard covers building a dashboard on its pages
// against the real services. A new dashboard opens for editing. A widget
// added and saved shows on the Overview.
func TestIntegrationEditDashboard(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	operator := site.browserFor(t, "olive").signIn(t, "operators")
	formHeader := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}, "Origin": {site.base}}
	csrf := operator.csrf(t)

	response, _ := operator.send(t, http.MethodPost, "/dashboards/new", url.Values{"_csrf": {csrf}}.Encode(), formHeader)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)

	edit := response.Header.Get("Location")
	require.True(t, strings.HasSuffix(edit, "/edit"), edit)

	_, body := operator.send(t, http.MethodGet, edit, "", nil)
	draft := regexp.MustCompile(`name="draft" value="([^"]*)"`).FindStringSubmatch(body)
	require.Len(t, draft, 2)

	response, body = operator.send(t, http.MethodPost, edit, url.Values{
		"_csrf": {csrf}, "draft": {html.UnescapeString(draft[1])}, "op": {"apply:wpower"}, "name": {"Power watch"},
		"editor.type": {"value"}, "editor.title": {"Watts now"}, "editor.server": {"r730xd"}, "editor.range": {"1h"},
		"editor.series": {"power_watts|"},
	}.Encode(), formHeader)
	require.Equal(t, http.StatusOK, response.StatusCode)

	draft = regexp.MustCompile(`name="draft" value="([^"]*)"`).FindStringSubmatch(body)
	require.Len(t, draft, 2)

	response, _ = operator.send(t, http.MethodPost, edit, url.Values{
		"_csrf": {csrf}, "draft": {html.UnescapeString(draft[1])}, "op": {"save"}, "name": {"Power watch"},
	}.Encode(), formHeader)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)

	_, body = operator.send(t, http.MethodGet, response.Header.Get("Location"), "", nil)
	assert.Contains(t, body, "Power watch")
	assert.Contains(t, body, "Watts now")
	assert.Contains(t, body, ">Edit dashboard<")
}

// TestIntegrationDashboard covers a dashboard built over the API and drawn
// on its page.
func TestIntegrationDashboard(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	operator := site.browserFor(t, "olive").signIn(t, "operators")

	response, body := operator.send(t, http.MethodPost, "/api/v1/dashboards",
		`{"name":"Mine","shared":false,"layout":{"widgets":[{"id":"a","type":"control","server":"r730xd",`+
			`"width":6,"height":"m","options":{"handoffLines":false,"shadeIdrac":false,"band":false}}]}}`,
		operator.bearer(t, "operators"))
	require.Equal(t, http.StatusCreated, response.StatusCode, body)

	var created dashboards.Dashboard

	require.NoError(t, json.Unmarshal([]byte(body), &created))

	response, body = operator.send(t, http.MethodGet, "/dashboards/"+created.ID, "", nil)
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.Contains(t, body, ">Mine")
	assert.Contains(t, body, "Fan control")
}

// TestIntegrationReadings covers readings stored by the writer and read
// back through the API.
func TestIntegrationReadings(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	writer := store.NewWriter(site.store, discard{}, retention.New(retention.Config{
		Store: site.store, Log: discard{}, Now: time.Now,
	}))

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		writer.Run(ctx)
	}()

	for i := range 10 {
		writer.Record("r730xd", &control.Sample{
			Time: time.Now().Add(-time.Duration(10-i) * time.Minute), Mode: control.ModeAuto,
			Readings: control.Readings{CPUs: []float64{45}},
		})
	}

	require.NoError(t, writer.Flush(t.Context()))
	cancel()
	<-done

	viewer := site.browserFor(t, "sam").signIn(t, "viewers")

	response, body := viewer.send(t, http.MethodGet, "/api/v1/servers/r730xd/series", "", nil)
	require.Equal(t, http.StatusOK, response.StatusCode)

	var catalog []charts.SeriesInfo

	require.NoError(t, json.Unmarshal([]byte(body), &catalog))
	require.NotEmpty(t, catalog)

	response, body = viewer.send(t, http.MethodGet, "/api/v1/readings?series="+strconv.FormatInt(catalog[0].ID, 10), "", nil)
	require.Equal(t, http.StatusOK, response.StatusCode, body)
	assert.Contains(t, body, `"buckets":[{`)
}

// TestIntegrationDisable covers an admin disabling a user. Their token stops
// working on its next request. Their event stream ends.
func TestIntegrationDisable(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	admin := site.browserFor(t, "nick").signIn(t, "admins")
	viewer := site.browserFor(t, "sam").signIn(t, "viewers")
	cli := viewer.bearer(t, "viewers")

	stream, closeStream := follow(t, viewer, cli)
	defer closeStream()

	response, body := admin.send(t, http.MethodPatch, "/api/v1/users/sam", `{"disabled":true}`, admin.bearer(t, "admins"))
	require.Equal(t, http.StatusOK, response.StatusCode, body)

	for stream.Scan() {
		continue
	}

	response, _ = viewer.send(t, http.MethodGet, "/api/v1/me", "", cli)
	assert.Equal(t, http.StatusForbidden, response.StatusCode)
}

// TestIntegrationLiveAndShutdown covers the event stream. It receives a
// recorded sample. Shutting down ends it without waiting on it.
func TestIntegrationLiveAndShutdown(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	viewer := site.browserFor(t, "sam").signIn(t, "viewers")

	stream, closeStream := follow(t, viewer, viewer.bearer(t, "viewers"))
	defer closeStream()

	received, sent := make(chan struct{}), make(chan struct{})

	go func() {
		defer close(sent)

		// The stream subscribes once its handler runs. Record until a sample
		// arrives.
		for {
			site.hub.Record("r730xd", &control.Sample{Time: time.Unix(2000, 0), Mode: control.ModeAuto})

			select {
			case <-received:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}()

	var data string

	for stream.Scan() {
		if payload, ok := strings.CutPrefix(stream.Text(), "data: "); ok {
			data = payload

			break
		}
	}

	close(received)
	<-sent
	assert.Contains(t, data, `"server":"r730xd"`)

	start := time.Now()

	site.hub.Close()
	require.NoError(t, site.app.Shutdown())
	assert.Less(t, time.Since(start), 5*time.Second, "the open stream does not hold up shutdown")
}

// follow opens a client's event stream.
//
// Parameters:
//   - t: the test.
//   - b: the client.
//   - header: its credentials.
//
// Returns:
//   - *bufio.Scanner: the stream's lines.
//   - func(): closes the stream.
func follow(t *testing.T, b *browser, header http.Header) (*bufio.Scanner, func()) {
	t.Helper()

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, b.site.base+"/api/v1/events", http.NoBody)
	require.NoError(t, err)

	request.Header = header.Clone()

	response, err := http.DefaultClient.Do(request) //nolint:bodyclose // The returned func closes the open stream.
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, response.StatusCode)

	return bufio.NewScanner(response.Body), func() { assert.NoError(t, response.Body.Close()) }
}

// actionsOf returns the actions of audit events.
//
// Parameters:
//   - events: the events.
//
// Returns:
//   - []string: their actions.
func actionsOf(events []store.Event) []string {
	actions := make([]string, 0, len(events))
	for _, event := range events {
		actions = append(actions, event.Action)
	}

	return actions
}

// Cookies returns the cookies a reply sets.
//
// Returns:
//   - []*http.Cookie: the cookies.
func (r reply) Cookies() []*http.Cookie {
	return r.cookies
}
