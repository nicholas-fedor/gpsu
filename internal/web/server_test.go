// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"io"
	"net"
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
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/owner"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/theme"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/assets"
	"github.com/nicholas-fedor/gpsu/internal/web/authn"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// recorder collects warnings.
type recorder struct {
	// warnings receives each warning's message.
	warnings chan string
}

// Debug discards a message.
func (recorder) Debug(context.Context, string, ...any) {}

// Info discards a message.
func (recorder) Info(context.Context, string, ...any) {}

// Warn records a message.
//
// Parameters:
//   - msg: the message.
func (l recorder) Warn(_ context.Context, msg string, _ ...any) {
	select {
	case l.warnings <- msg:
	default:
	}
}

// waitingOwner is an owner setup that waits for its setup code. It refuses
// every code.
type waitingOwner struct{}

// Pending reports that setup waits.
//
// Returns:
//   - bool: always true.
func (waitingOwner) Pending() bool {
	return true
}

// Complete refuses the setup code.
//
// Returns:
//   - auth.Identity: no identity.
//   - error: always [owner.ErrCode].
func (waitingOwner) Complete(context.Context, *owner.Setup) (auth.Identity, error) {
	return auth.Identity{}, owner.ErrCode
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

// newApp returns a server with no servers of its own.
//
// Parameters:
//   - t: the test.
//   - public: the server's public URL.
//   - proxies: the reverse proxies it trusts, or nil.
//   - setup: the owner's setup, or nil once gpsu has an owner.
//
// Returns:
//   - *App: the server.
//   - recorder: its logger.
func newApp(t *testing.T, public string, proxies []string, setup authn.Owner) (*App, recorder) {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	publicURL, err := url.Parse(public)
	require.NoError(t, err)

	log := recorder{warnings: make(chan string, 4)}
	roles := access.New(access.Config{Store: database, Now: time.Now, Log: log})

	return New(&Deps{
		Access: roles, Auth: auth.New(auth.Config{}), Owner: setup, Charts: nil, Dashboards: nil, History: database,
		Overrides: nil, Users: users.New(users.Config{
			Access: roles, Store: database, Now: time.Now, Log: log,
			Limits: signin.New(signin.Config{Store: database, Log: log, Now: nil}),
		}),
		Sessions: store.NewSessions(database), Log: log, Live: live.New(nil), Configs: control.Configs{}, PublicURL: publicURL,
		TrustedProxies: proxies, Themes: theme.New(theme.Config{Store: database, Log: log, Now: time.Now}),
	}), log
}

// get requests a path of gpsu.example.
//
// Parameters:
//   - t: the test.
//   - app: the server.
//   - target: the URL.
//
// Returns:
//   - reply: the response.
//   - string: its body.
func get(t *testing.T, app *App, target string) (reply, string) {
	t.Helper()

	response, err := app.app.Test(httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody),
		fiber.TestConfig{Timeout: 10 * time.Second})
	require.NoError(t, err)

	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	return reply{Header: response.Header, cookies: response.Cookies(), StatusCode: response.StatusCode}, string(body)
}

// TestHostAndHeaders covers a request for another host being refused with
// 421 Misdirected Request. Its message names neither gpsu nor the public
// URL. The test also covers the security headers on every response.
func TestHostAndHeaders(t *testing.T) {
	t.Parallel()

	app, _ := newApp(t, "http://gpsu.example", nil, nil)

	for _, target := range []string{"http://rebound.example/api/v1/me", "http://rebound.example/"} {
		response, body := get(t, app, target)
		assert.Equal(t, http.StatusMisdirectedRequest, response.StatusCode, target)
		assert.JSONEq(t, `{"error":"This address isn't served here. Use the address this site was set up with."}`, body)
		assert.NotContains(t, body, "gpsu", target)
	}

	response, body := get(t, app, "http://gpsu.example/api/v1/me")
	assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
	assert.JSONEq(t, `{"error":"sign in first"}`, body)
	assert.Equal(t, contentSecurityPolicy, response.Header.Get("Content-Security-Policy"))
	assert.Equal(t, "same-origin", response.Header.Get("Referrer-Policy"))
	assert.NotEmpty(t, response.Header.Get("X-Request-ID"))
}

// TestFormOverHTTPS covers the owner setup form behind a reverse proxy
// that ends TLS. The proxy is trusted, so the request counts as HTTPS. Over
// HTTPS the CSRF check needs the page's origin or its URL. The setup page
// sends "Referrer-Policy: same-origin". A browser on it sends both with the
// form's POST, and the POST reaches the setup. Under "no-referrer" it sends
// "Origin: null" and no Referer. The check refuses that. Each case holds a
// valid CSRF token, so only the origin decides.
func TestFormOverHTTPS(t *testing.T) {
	t.Parallel()

	// The connection app.Test makes comes from 0.0.0.0.
	app, _ := newApp(t, "https://gpsu.example", []string{"0.0.0.0"}, waitingOwner{})

	for name, test := range map[string]struct {
		header http.Header
		want   int
	}{
		"same-origin": {
			header: http.Header{"Origin": {"https://gpsu.example"}, "Referer": {"https://gpsu.example/auth/setup"}},
			want:   http.StatusBadRequest,
		},
		"no-referrer": {header: http.Header{"Origin": {"null"}}, want: http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			pageRequest := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
				"http://gpsu.example/auth/setup", http.NoBody)
			pageRequest.Header.Set("X-Forwarded-Proto", "https")

			page, err := app.app.Test(pageRequest, fiber.TestConfig{Timeout: 10 * time.Second})
			require.NoError(t, err)
			require.NoError(t, page.Body.Close())
			require.Equal(t, http.StatusOK, page.StatusCode)
			assert.Equal(t, "same-origin", page.Header.Get("Referrer-Policy"))

			var token string

			for _, cookie := range page.Cookies() {
				if cookie.Name == csrf.ConfigDefault.CookieName {
					token = cookie.Value
				}
			}

			require.NotEmpty(t, token)

			form := url.Values{
				ui.CSRFField: {token}, "code": {"WRONG"}, "username": {"riley"},
				"password": {"correct horse battery"}, "confirm": {"correct horse battery"},
			}.Encode()
			request := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
				"http://gpsu.example/auth/setup", strings.NewReader(form))
			request.Header = test.header.Clone()
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			request.Header.Set("X-Forwarded-Proto", "https")

			for _, cookie := range page.Cookies() {
				request.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value}) //nolint:exhaustruct // A request's cookie carries only its name and value.
			}

			response, err := app.app.Test(request, fiber.TestConfig{Timeout: 10 * time.Second})
			require.NoError(t, err)
			require.NoError(t, response.Body.Close())
			assert.Equal(t, test.want, response.StatusCode)
		})
	}
}

// TestRoutes covers what the server mounts: the assets, sign-in, the API,
// and the pages.
func TestRoutes(t *testing.T) {
	t.Parallel()

	app, _ := newApp(t, "http://gpsu.example", nil, nil)

	for target, want := range map[string]int{
		"http://gpsu.example" + assets.Path("app.css"): http.StatusOK,
		"http://gpsu.example/api/v1/servers":           http.StatusUnauthorized,
		"http://gpsu.example/":                         http.StatusSeeOther,
		"http://gpsu.example/nothing":                  http.StatusNotFound,
	} {
		response, _ := get(t, app, target)
		assert.Equal(t, want, response.StatusCode, target)
	}
}

// TestPanicRecovered covers a handler that panics. The client gets a bare 500.
// The server goes on serving.
func TestPanicRecovered(t *testing.T) {
	t.Parallel()

	app, _ := newApp(t, "http://gpsu.example", nil, nil)
	app.app.Get("/panic", func(fiber.Ctx) error { panic("handler bug") })

	response, body := get(t, app, "http://gpsu.example/panic")
	assert.Equal(t, http.StatusInternalServerError, response.StatusCode)
	assert.JSONEq(t, `{"error":"internal error"}`, body)

	response, _ = get(t, app, "http://gpsu.example/api/v1/me")
	assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
}

// TestUnexpectedError covers a handler failing with an error of its own. The
// error is logged. The client sees only an internal error.
func TestUnexpectedError(t *testing.T) {
	t.Parallel()

	app, log := newApp(t, "http://gpsu.example", nil, nil)
	app.app.Get("/fail", func(fiber.Ctx) error { return errors.New("database password is hunter2") })

	response, body := get(t, app, "http://gpsu.example/fail")
	assert.Equal(t, http.StatusInternalServerError, response.StatusCode)
	assert.NotContains(t, body, "hunter2")
	assert.Equal(t, "Request failed", <-log.warnings)
}

// Cookies returns the cookies a reply sets.
//
// Returns:
//   - []*http.Cookie: the cookies.
func (r reply) Cookies() []*http.Cookie {
	return r.cookies
}

// TestValuesOutliveRequest covers a value read from one request and kept
// after it. Services keep names from forms such as a new server's. A later
// request must not change them.
func TestValuesOutliveRequest(t *testing.T) {
	t.Parallel()

	app, _ := newApp(t, "http://gpsu.example", nil, nil)

	var kept []string

	app.app.Get("/keep/:name", func(c fiber.Ctx) error {
		kept = append(kept, c.Params("name"), c.Query("tag"))

		return c.SendStatus(http.StatusNoContent)
	})

	for _, target := range []string{"/keep/r630-lab?tag=lab", "/keep/r730xd?tag=prod"} {
		response, _ := get(t, app, "http://gpsu.example"+target)
		require.Equal(t, http.StatusNoContent, response.StatusCode)
	}

	assert.Equal(t, []string{"r630-lab", "lab", "r730xd", "prod"}, kept)
}

// TestShutdownBeforeServe covers a shutdown that comes before the server
// begins to accept. Serve then returns at once instead of serving forever.
// It also covers a shutdown while Serve accepts.
func TestShutdownBeforeServe(t *testing.T) {
	t.Parallel()

	app, _ := newApp(t, "http://gpsu.example", nil, nil)
	require.NoError(t, app.Shutdown())

	var config net.ListenConfig

	listener, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	served := make(chan error, 1)

	go func() { served <- app.Serve(listener) }()

	select {
	case result := <-served:
		require.NoError(t, result)
	case <-time.After(5 * time.Second):
		t.Fatal("Serve kept serving after Shutdown")
	}

	running, _ := newApp(t, "http://gpsu.example", nil, nil)

	listener, err = config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	go func() { served <- running.Serve(listener) }()

	require.Eventually(t, func() bool {
		var dialer net.Dialer

		conn, dialErr := dialer.DialContext(t.Context(), "tcp", listener.Addr().String())
		if dialErr == nil {
			_ = conn.Close()
		}

		return dialErr == nil
	}, 5*time.Second, 10*time.Millisecond)

	require.NoError(t, running.Shutdown())
	require.NoError(t, <-served)
}
