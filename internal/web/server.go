// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/helmet"
	"github.com/gofiber/fiber/v3/middleware/hostauthorization"
	"github.com/gofiber/fiber/v3/middleware/logger"
	recoverer "github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/gofiber/fiber/v3/middleware/requestid"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/theme"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/assets"
	"github.com/nicholas-fedor/gpsu/internal/web/authn"
	"github.com/nicholas-fedor/gpsu/internal/web/browser"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/widgets"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// Access shows and changes what each role may do for the API and the pages.
type Access interface {
	rest.Access
	pages.Access
}

// Factors keeps local accounts' second factors for sign-in and My account.
// [factors.Service] implements it.
type Factors interface {
	authn.Factors
	pages.Factors
}

// Overrides reads and changes overrides for the API and the pages.
type Overrides interface {
	rest.Overrides
	pages.Overrides
}

// Curves reads and changes which curve each server runs for the API and the
// pages.
type Curves interface {
	rest.Curves
	pages.Curves
}

// Defaults are the choices forms offer and start with for the API and the
// pages.
type Defaults interface {
	rest.Defaults
	pages.Defaults
}

// Charts reads the chartable series for the API and the pages.
type Charts interface {
	rest.Charts
	widgets.Charts
}

// Dashboards keeps the dashboards and how the site offers them for the API
// and the pages.
type Dashboards interface {
	rest.Dashboards
	pages.Dashboards
}

// Inventory keeps the servers gpsu controls for the API and the pages.
type Inventory interface {
	rest.Inventory
	pages.Inventory
}

// History is the stored history for the API and the pages.
type History interface {
	rest.History
	pages.History
}

// Themes picks, lists, and serves the themes for the pages.
type Themes interface {
	pages.Themes
	assets.Themes
}

// BackupPlans keeps when the daily backup runs and how many backups stay.
type BackupPlans interface {
	rest.BackupPlans
	pages.BackupPlans
}

// Retention keeps how long the history stays.
type Retention interface {
	rest.Retention
	pages.Retention
}

// Learning keeps the learning settings.
type Learning interface {
	rest.Learning
	pages.Learning
}

// Deps are what the web server serves from.
type Deps struct {
	// Access shows and changes what each role may do.
	Access Access

	// Auth signs users in through the identity provider, or is nil without
	// one.
	Auth authn.Authenticator

	// Local signs users in to local accounts, or is nil without them.
	Local authn.Local

	// Accounts adds local accounts, or is nil without them.
	Accounts pages.Accounts

	// Owner sets up gpsu's owner with the setup code, or is nil without
	// local accounts.
	Owner authn.Owner

	// Factors keeps local accounts' second factors, or is nil without
	// them.
	Factors Factors

	// Charts serves chartable series and their readings.
	Charts Charts

	// Dashboards keeps the dashboards users build.
	Dashboards Dashboards

	// History is the stored history.
	History History

	// Overrides sets and clears overrides.
	Overrides Overrides

	// Defaults are the choices forms offer and start with.
	Defaults Defaults

	// Curves reads and changes which curve each server runs.
	Curves Curves

	// Users decides access and manages users.
	Users users.Manager

	// Sessions keeps web sessions.
	Sessions fiber.Storage

	// Log records requests and failures.
	Log control.Logger

	// Status reports how gpsu is doing for the Status page.
	Status pages.Status

	// Backups keeps the backups and restores them for the Backups page.
	Backups pages.Backups

	// Themes picks, lists, and serves the themes.
	Themes Themes

	// Inventory keeps the servers gpsu controls.
	Inventory Inventory

	// Provider keeps the identity provider, or is nil.
	Provider rest.Provider

	// Limits keeps the limits on signing in, or is nil.
	Limits rest.Limits

	// Notifications keeps the notification targets and where they may send,
	// or is nil for no notifications.
	Notifications rest.Notifications

	// Configs holds each server's configuration by name.
	Configs pages.Configs

	// BackupPlans keeps when the daily backup runs and how many backups
	// stay.
	BackupPlans BackupPlans

	// Retention keeps how long the history stays.
	Retention Retention

	// Learning keeps the learning settings, or is nil for none.
	Learning Learning

	// Live is the servers' live state.
	Live *live.Hub

	// PublicURL is the URL users reach gpsu at.
	PublicURL *url.URL

	// TrustedProxies are the reverse proxies whose X-Forwarded-For header
	// names the client.
	TrustedProxies []string

	// Profiling serves pprof to admins under the API.
	Profiling bool
}

// App is the API's HTTP server.
type App struct {
	// app serves the routes.
	app *fiber.App

	// listener is the listener Serve was given, or nil before Serve.
	listener net.Listener

	// deps are what the routes serve from.
	deps Deps

	// mu guards listener and stopped.
	mu sync.Mutex

	// stopped reports that Shutdown ran.
	stopped bool
}

// errorBody is a JSON error response.
type errorBody struct {
	// Error is what went wrong.
	Error string `json:"error"`
}

// contentSecurityPolicy lets pages load only gpsu's own scripts, styles,
// fonts, and images. Pages run no inline code.
const contentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; " +
	"img-src 'self'; " +
	"connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

// referrerPolicy lets the browser name the page a request comes from only to
// gpsu itself. Other sites get no referrer. The CSRF check needs that origin.
// Under "no-referrer" a browser sends "Origin: null" with a form's POST (Fetch
// Standard, §3.2 "Origin header"). Over HTTPS the check then refuses any POST
// that has neither a real Origin nor a Referer.
const referrerPolicy = "same-origin"

// Server timeouts and limits. There is no write timeout. Event streams stay
// open.
const (
	// readTimeout bounds reading a request.
	readTimeout = 30 * time.Second

	// idleTimeout closes an idle keep-alive connection.
	idleTimeout = 2 * time.Minute

	// shutdownTimeout bounds closing open connections on shutdown.
	shutdownTimeout = 5 * time.Second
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

// What a client sees of a failure.
var (
	// errInternal is what a client sees of an unexpected failure.
	errInternal = errors.New("internal error")

	// misdirected refuses a request for a host other than the public URL's.
	// RFC 9110 Section 15.5.20 defines 421 Misdirected Request for this. The
	// message names neither gpsu nor its address. A page from another site can
	// read it after a DNS rebinding attack. The host check therefore answers
	// with it as JSON itself. It never reaches the error page, which names
	// gpsu.
	misdirected = errorBody{Error: "This address isn't served here. Use the address this site was set up with."}
)

// New builds the API's routes and middleware.
//
// Parameters:
//   - deps: what the routes serve from.
//
// Returns:
//   - *App: the server, not yet listening.
func New(deps *Deps) *App {
	server := &App{app: nil, listener: nil, deps: *deps, mu: sync.Mutex{}, stopped: false}

	// Immutable copies every value a handler reads from a request. Without
	// it, a value points into a buffer that the next request overwrites.
	// Services keep values such as a new server's name long after the
	// request ends.
	server.app = fiber.New(fiber.Config{
		Immutable:    true,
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

// Serve serves on a listener until Shutdown. After Shutdown, it closes the
// listener and returns at once.
//
// Parameters:
//   - listener: the listener, already bound.
//
// Returns:
//   - error: a failure to serve.
func (s *App) Serve(listener net.Listener) error {
	s.mu.Lock()

	stopped := s.stopped
	if !stopped {
		s.listener = listener
	}

	s.mu.Unlock()

	if stopped {
		_ = listener.Close()

		return nil
	}

	err := s.app.Listener(listener, fiber.ListenConfig{DisableStartupMessage: true})

	s.mu.Lock()

	stopped = s.stopped
	s.mu.Unlock()

	if stopped && errors.Is(err, net.ErrClosed) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("api: serve: %w", err)
	}

	return nil
}

// Shutdown ends the event streams. It then closes the server. It waits at most
// a few seconds for open requests. A Serve that has not begun yet returns at
// once.
//
// Returns:
//   - error: a failure to close.
func (s *App) Shutdown() error {
	s.deps.Live.Close()

	// Fiber's own shutdown does nothing to a server that hasn't begun to
	// accept yet. Closing the listener stops one that begins afterwards.
	s.mu.Lock()

	s.stopped = true

	if s.listener != nil {
		_ = s.listener.Close()
	}

	s.mu.Unlock()

	err := s.app.ShutdownWithTimeout(shutdownTimeout)
	if err != nil && !errors.Is(err, net.ErrClosed) {
		return fmt.Errorf("api: shut down: %w", err)
	}

	return nil
}

// handleError answers a failed request. A browser that shows the answer as
// a page gets a page that says what went wrong and offers a way on. htmx
// puts that page in place of the whole page. The API and scripts get a JSON
// error instead. A *fiber.Error shows its message there. Anything else is
// logged and shown only as an internal error. That way failures never leak
// detail to clients.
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

	// Routes match without regard to case, so the API's prefix does too.
	path := c.Path()
	api := len(path) >= len(rest.Prefix) && strings.EqualFold(path[:len(rest.Prefix)], rest.Prefix)

	if api || !browser.WantsPage(c) {
		return c.Status(code).JSON(errorBody{Error: message})
	}

	return browser.ShowNotice(c, code, browser.PageOf(code, err))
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

// routes installs the middleware and routes. The order matters. Panics are
// recovered first. Then every request gets an ID, a log line, security
// headers, and a host check. Sessions and CSRF apply only where a browser
// signs in or calls the API.
func (s *App) routes() {
	s.app.Use(
		recoverer.New(recoverer.Config{EnableStackTrace: true, StackTraceHandler: s.logPanic}),
		requestid.New(),
		logger.New(logger.Config{LoggerFunc: s.logRequest}),
		helmet.New(helmet.Config{ContentSecurityPolicy: contentSecurityPolicy, ReferrerPolicy: referrerPolicy}),
		hostauthorization.New(hostauthorization.Config{
			AllowedHosts: []string{s.deps.PublicURL.Host},
			ErrorHandler: func(c fiber.Ctx, _ error) error {
				return c.Status(fiber.StatusMisdirectedRequest).JSON(misdirected)
			},
		}),
		s.siteThemes,
	)

	signIn := authn.New(authn.Deps{
		Auth: s.deps.Auth, Local: s.deps.Local, Owner: s.deps.Owner, Factors: s.deps.Factors, Users: s.deps.Users,
		Audit:    s.deps.History,
		Sessions: s.deps.Sessions, Log: s.deps.Log, PublicURL: s.deps.PublicURL,
	})

	s.app.Get(assets.Prefix+"*", assets.Serve)
	s.app.Get("/favicon.ico", assets.Favicon)
	s.app.Get(theme.SheetPrefix+":file", assets.ThemeSheets(s.deps.Themes))
	signIn.Register(s.app.Group("/auth"))

	rest.New(&rest.Deps{
		Access: s.deps.Access, Charts: s.deps.Charts, Dashboards: s.deps.Dashboards, History: s.deps.History,
		Overrides: s.deps.Overrides, Defaults: s.deps.Defaults, Curves: s.deps.Curves, Users: s.deps.Users,
		Log: s.deps.Log, Live: s.deps.Live, Profiling: s.deps.Profiling, Notifications: s.deps.Notifications,
		Inventory: s.deps.Inventory, Provider: s.deps.Provider, Limits: s.deps.Limits,
		BackupPlans: s.deps.BackupPlans, Retention: s.deps.Retention, Learning: s.deps.Learning,
	}).Register(s.app.Group(rest.Prefix, signIn.Sessions(), signIn.Forgery(), signIn.Authenticate))
	pages.New(&pages.Deps{
		Users: s.deps.Users, Access: s.deps.Access, Dashboards: s.deps.Dashboards, Charts: s.deps.Charts,
		History: s.deps.History, Overrides: s.deps.Overrides, Defaults: s.deps.Defaults, Curves: s.deps.Curves,
		Live: s.deps.Live, Status: s.deps.Status, Backups: s.deps.Backups, Configs: s.deps.Configs,
		BackupPlans: s.deps.BackupPlans, Retention: s.deps.Retention, Learning: s.deps.Learning,
		Notifications: s.deps.Notifications,
		Accounts:      s.deps.Accounts,
		Themes:        s.deps.Themes, PublicURL: s.deps.PublicURL.String(), Inventory: s.deps.Inventory,
		Provider: s.deps.Provider, Limits: s.deps.Limits, Factors: s.deps.Factors,
	}).Register(s.app, signIn.Sessions(), signIn.Forgery(), signIn.SignedIn)
}

// siteThemes gives every request the site's default themes. A page drawn
// before sign-in links them. A signed-in page replaces them with the
// user's own. A failure to read them leaves the built-in colors.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: what the next handler returns.
func (s *App) siteThemes(c fiber.Ctx) error {
	selection, err := s.deps.Themes.Pick(c.Context(), theme.Choice{Mode: "", Light: "", Dark: ""})
	if err != nil {
		s.deps.Log.Warn(c.Context(), "Reading the site's themes failed", keyError, err)

		return c.Next()
	}

	c.SetContext(layout.WithThemes(c.Context(), layout.ThemesOf(&selection)))

	return c.Next()
}
