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
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/theme"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/assets"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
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

// reply is a response whose body is already read and closed.
type reply struct {
	// Header are the response's headers.
	Header http.Header

	// cookies are the cookies it sets.
	cookies []*http.Cookie

	// StatusCode is the status code.
	StatusCode int
}

// newApp returns the server for gpsu.example. It has no servers.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *App: the server.
//   - recorder: its logger.
func newApp(t *testing.T) (*App, recorder) {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	public, err := url.Parse("http://gpsu.example")
	require.NoError(t, err)

	log := recorder{warnings: make(chan string, 4)}
	roles := access.New(access.Config{Store: database, Now: time.Now, Log: log})

	return New(&Deps{
		Access: roles, Auth: auth.New(auth.Config{}), Charts: nil, Dashboards: nil, History: database,
		Overrides: nil, Users: users.New(users.Config{
			Access: roles, Store: database, Now: time.Now, Log: log,
			Limits: signin.New(signin.Config{Store: database, Log: log, Now: nil}),
		}),
		Sessions: store.NewSessions(database), Log: log, Live: live.New(nil), Configs: control.Configs{}, PublicURL: public,
		TrustedProxies: nil, Themes: theme.New(theme.Config{Store: database, Log: log, Now: time.Now}),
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

	app, _ := newApp(t)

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
	assert.NotEmpty(t, response.Header.Get("X-Request-ID"))
}

// TestRoutes covers what the server mounts: the assets, sign-in, the API,
// and the pages.
func TestRoutes(t *testing.T) {
	t.Parallel()

	app, _ := newApp(t)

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

	app, _ := newApp(t)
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

	app, log := newApp(t)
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

	app, _ := newApp(t)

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

	app, _ := newApp(t)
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

	running, _ := newApp(t)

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
