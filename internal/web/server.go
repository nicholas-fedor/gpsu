// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"runtime/debug"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/extractors"
	"github.com/gofiber/fiber/v3/middleware/csrf"
	"github.com/gofiber/fiber/v3/middleware/helmet"
	"github.com/gofiber/fiber/v3/middleware/hostauthorization"
	"github.com/gofiber/fiber/v3/middleware/limiter"
	"github.com/gofiber/fiber/v3/middleware/logger"
	recoverer "github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/gofiber/fiber/v3/middleware/requestid"
	"github.com/gofiber/fiber/v3/middleware/session"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// Authenticator signs users in and verifies bearer tokens. [auth.Authenticator]
// implements it.
type Authenticator interface {
	// Begin starts a browser sign-in.
	//
	// Parameters:
	//   - ctx: carries values.
	//
	// Returns:
	//   - auth.Login: the sign-in.
	//   - error: [auth.ErrUnavailable] while the provider cannot be reached.
	Begin(ctx context.Context) (auth.Login, error)

	// Finish completes a browser sign-in.
	//
	// Parameters:
	//   - ctx: carries values.
	//   - login: the sign-in Begin started.
	//   - state: the callback's state.
	//   - code: the callback's authorization code.
	//
	// Returns:
	//   - auth.Identity: the user's identity.
	//   - error: [auth.ErrUnauthenticated], or [auth.ErrUnavailable].
	Finish(ctx context.Context, login auth.Login, state, code string) (auth.Identity, error)

	// Bearer verifies a command-line client's access token.
	//
	// Parameters:
	//   - ctx: carries values.
	//   - raw: the token.
	//
	// Returns:
	//   - auth.Identity: the user's identity.
	//   - error: [auth.ErrUnauthenticated], or [auth.ErrUnavailable].
	Bearer(ctx context.Context, raw string) (auth.Identity, error)
}

// Deps are what the web server serves from.
type Deps struct {
	// Access shows and changes what each role may do.
	Access rest.Access

	// Auth signs users in.
	Auth Authenticator

	// Charts serves chartable series and their readings.
	Charts rest.Charts

	// Dashboards keeps the dashboards users build.
	Dashboards rest.Dashboards

	// History is the stored history.
	History rest.History

	// Overrides sets and clears overrides.
	Overrides rest.Overrides

	// Users decides access and manages users.
	Users users.Manager

	// Sessions keeps web sessions.
	Sessions fiber.Storage

	// Log records requests and failures.
	Log control.Logger

	// Live is the servers' live state.
	Live *live.Hub

	// Configs are each server's configuration, by name.
	Configs map[string]control.Config

	// PublicURL is the URL users reach gpsu at.
	PublicURL *url.URL

	// TrustedProxies are the reverse proxies whose X-Forwarded-For header
	// names the client.
	TrustedProxies []string
}

// App is the API's HTTP server.
type App struct {
	// app serves the routes.
	app *fiber.App

	// deps are what the routes serve from.
	deps Deps
}

// errorBody is a JSON error response.
type errorBody struct {
	// Error is what went wrong.
	Error string `json:"error"`
}

// Cookie and header names.
const (
	// sessionCookie names the session cookie.
	sessionCookie = "gpsu_session"

	// csrfHeader carries the CSRF token of a script's request.
	csrfHeader = "X-Csrf-Token"

	// contentSecurityPolicy lets pages load only gpsu's own scripts, styles,
	// and images, and run no inline code.
	contentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; " +
		"connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

	// csrfField carries the CSRF token of a form.
	csrfField = "_csrf"
)

// Server timeouts and limits. There is no write timeout, since event streams
// stay open.
const (
	// readTimeout bounds reading a request.
	readTimeout = 30 * time.Second

	// idleTimeout closes an idle keep-alive connection.
	idleTimeout = 2 * time.Minute

	// shutdownTimeout bounds closing open connections on shutdown.
	shutdownTimeout = 5 * time.Second

	// sessionIdle ends a session unused this long.
	sessionIdle = 12 * time.Hour

	// SessionLifetime ends a session this long after it began.
	SessionLifetime = 7 * 24 * time.Hour

	// signInLimit is how many sign-in requests one client may make per
	// signInWindow.
	signInLimit = 30

	// signInWindow is the sign-in rate limit's window.
	signInWindow = time.Minute
)

// Log keys.
const (
	keyMethod    = "method"
	keyPath      = "path"
	keyStatus    = "status"
	keyDuration  = "duration"
	keyRequestID = "request_id"
	keyPanic     = "panic"
	keyStack     = "stack"
	keyError     = "error"
)

// errInternal is what a client sees of an unexpected failure.
var errInternal = errors.New("internal error")

// New builds the API's routes and middleware.
//
// Parameters:
//   - deps: what the routes serve from.
//
// Returns:
//   - *App: the server, not yet listening.
func New(deps Deps) *App {
	server := &App{app: nil, deps: deps}

	server.app = fiber.New(fiber.Config{
		ErrorHandler: server.handleError,
		ReadTimeout:  readTimeout,
		IdleTimeout:  idleTimeout,
		TrustProxy:   len(deps.TrustedProxies) > 0,
		TrustProxyConfig: fiber.TrustProxyConfig{
			Proxies: deps.TrustedProxies, LinkLocal: false, Loopback: false, Private: false, UnixSocket: false,
		},
		ProxyHeader: fiber.HeaderXForwardedFor,
	})

	server.routes()

	return server
}

// Serve serves on a listener until Shutdown.
//
// Parameters:
//   - listener: the listener, already bound.
//
// Returns:
//   - error: a failure to serve.
func (s *App) Serve(listener net.Listener) error {
	err := s.app.Listener(listener, fiber.ListenConfig{DisableStartupMessage: true})
	if err != nil {
		return fmt.Errorf("api: serve: %w", err)
	}

	return nil
}

// Shutdown ends the event streams, then closes the server, waiting at most a
// few seconds for open requests.
//
// Returns:
//   - error: a failure to close.
func (s *App) Shutdown() error {
	s.deps.Live.Close()

	err := s.app.ShutdownWithTimeout(shutdownTimeout)
	if err != nil {
		return fmt.Errorf("api: shut down: %w", err)
	}

	return nil
}

// handleError answers a failed request with a JSON error. A *fiber.Error
// shows its message. Anything else is logged and shown only as an internal
// error, so failures never leak detail to clients.
//
// Parameters:
//   - c: the request.
//   - err: the failure.
//
// Returns:
//   - error: a failure to write the response.
func (s *App) handleError(c fiber.Ctx, err error) error {
	code, message := fiber.StatusInternalServerError, errInternal.Error()

	if fiberErr, ok := errors.AsType[*fiber.Error](err); ok {
		code, message = fiberErr.Code, fiberErr.Message
	} else {
		s.deps.Log.Warn(c.Context(), "Request failed", keyMethod, c.Method(), keyPath, c.Path(),
			keyRequestID, requestid.FromContext(c), keyError, err)
	}

	return c.Status(code).JSON(errorBody{Error: message})
}

// logPanic logs a recovered panic with its stack.
//
// Parameters:
//   - c: the request.
//   - recovered: the panic's value.
func (s *App) logPanic(c fiber.Ctx, recovered any) {
	s.deps.Log.Warn(c.Context(), "Request panicked", keyMethod, c.Method(), keyPath, c.Path(),
		keyRequestID, requestid.FromContext(c), keyPanic, fmt.Sprint(recovered), keyStack, string(debug.Stack()))
}

// logRequest logs one finished request.
//
// Parameters:
//   - c: the request.
//   - data: the request's timing.
//   - cfg: unused.
//
// Returns:
//   - error: always nil.
func (s *App) logRequest(c fiber.Ctx, data *logger.Data, _ *logger.Config) error {
	s.deps.Log.Debug(c.Context(), "Request", keyMethod, c.Method(), keyPath, c.Path(),
		keyStatus, c.Response().StatusCode(), keyDuration, data.Stop.Sub(data.Start),
		keyRequestID, requestid.FromContext(c))

	return nil
}

// now returns the current time.
//
// Returns:
//   - [time.Time]: the time.
func (*App) now() time.Time {
	return time.Now()
}

// routes installs the middleware and routes. The order matters: panics are
// recovered first, then every request gets an ID, a log line, security
// headers, and a host check. Sessions and CSRF apply only where a browser
// signs in or calls the API.
func (s *App) routes() {
	secure := s.deps.PublicURL.Scheme == "https"

	s.app.Use(
		recoverer.New(recoverer.Config{EnableStackTrace: true, StackTraceHandler: s.logPanic}),
		requestid.New(),
		logger.New(logger.Config{LoggerFunc: s.logRequest}),
		helmet.New(helmet.Config{ContentSecurityPolicy: contentSecurityPolicy}),
		hostauthorization.New(hostauthorization.Config{AllowedHosts: []string{s.deps.PublicURL.Host}}),
	)

	sessions, sessionStore := session.NewWithStore(session.Config{
		Storage:         s.deps.Sessions,
		Next:            hasAuthorization,
		Extractor:       extractors.FromCookie(sessionCookie),
		CookieSecure:    secure,
		CookieHTTPOnly:  true,
		CookieSameSite:  fiber.CookieSameSiteLaxMode,
		CookiePath:      "/",
		IdleTimeout:     sessionIdle,
		AbsoluteTimeout: SessionLifetime,
	})

	forgery := csrf.New(csrf.Config{
		Session:        sessionStore,
		Next:           hasAuthorization,
		Extractor:      extractors.Chain(extractors.FromHeader(csrfHeader), extractors.FromForm(csrfField)),
		CookieSecure:   secure,
		CookieHTTPOnly: true,
		CookieSameSite: fiber.CookieSameSiteLaxMode,
		TrustedOrigins: []string{s.deps.PublicURL.Scheme + "://" + s.deps.PublicURL.Host},
		IdleTimeout:    sessionIdle,
	})

	s.app.Get(ui.AssetPrefix+"*", staticAsset)

	signIn := s.app.Group("/auth", limiter.New(limiter.Config{Max: signInLimit, Expiration: signInWindow}),
		sessions, forgery)
	signIn.Get("/login", s.login)
	signIn.Get("/callback", s.callback)
	signIn.Post("/logout", s.logout)

	rest.New(rest.Deps{
		Access: s.deps.Access, Charts: s.deps.Charts, Dashboards: s.deps.Dashboards, History: s.deps.History,
		Overrides: s.deps.Overrides, Users: s.deps.Users, Log: s.deps.Log, Live: s.deps.Live,
	}).Register(s.app.Group("/api/v1", sessions, forgery, s.authenticate))
	pages.New(pages.Deps{
		Users: s.deps.Users, Dashboards: s.deps.Dashboards, Charts: s.deps.Charts, History: s.deps.History,
		Overrides: s.deps.Overrides, Live: s.deps.Live, Configs: s.deps.Configs,
	}).Register(s.app, sessions, forgery, s.signedIn)
}
