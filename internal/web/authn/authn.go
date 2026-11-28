// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"context"
	"net/url"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/extractors"
	"github.com/gofiber/fiber/v3/middleware/csrf"
	"github.com/gofiber/fiber/v3/middleware/limiter"
	"github.com/gofiber/fiber/v3/middleware/session"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/factors"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// Authenticator signs users in with the identity provider and verifies the
// command-line clients' tokens. [auth.Authenticator] implements it.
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

	// CLIClients returns the public clients the command line signs in
	// through.
	//
	// Returns:
	//   - []auth.Client: the clients, which hold no secret.
	CLIClients() []auth.Client

	// Enabled reports whether an identity provider is set. An admin can set
	// or remove it while gpsu runs.
	//
	// Returns:
	//   - bool: true with a provider.
	Enabled() bool

	// Name names the provider on the sign-in page.
	//
	// Returns:
	//   - string: the name, or "" for a generic name.
	Name() string
}

// Users decides who gets in and records their sign-ins. It also ends a login
// at sign-out.
type Users interface {
	users.Gate

	// RevokeLogin ends one of a user's logins.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who ends it.
	//   - subject: the user.
	//   - id: the login.
	//
	// Returns:
	//   - error: [users.ErrNotFound], or a failed statement.
	RevokeLogin(ctx context.Context, actor, subject, id string) error
}

// Auditor appends to the audit log.
type Auditor interface {
	// Audit appends an event to the audit log.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - event: the event.
	//
	// Returns:
	//   - error: a failed insert.
	Audit(ctx context.Context, event store.Event) error
}

// Local signs users in to local accounts with a password.
// [accounts.Service] implements it.
type Local interface {
	// SignIn checks a username and password.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - username: the username, as typed.
	//   - typed: the password.
	//
	// Returns:
	//   - auth.Identity: the account's identity.
	//   - error: [accounts.ErrRefused], an [*accounts.ThrottledError], or
	//     ctx's error.
	SignIn(ctx context.Context, username string, typed secret.Secret) (auth.Identity, error)

	// Known reports whether a username names an account. Only a known
	// username is logged. A mistyped one may be a password.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - username: the username, as typed.
	//
	// Returns:
	//   - bool: true when it names one.
	Known(ctx context.Context, username string) bool

	// Setup returns the account a setup link sets the password of.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - link: the link's secret.
	//
	// Returns:
	//   - accounts.Pending: the account.
	//   - error: [accounts.ErrLinkUsed], or a failed query.
	Setup(ctx context.Context, link secret.Secret) (accounts.Pending, error)

	// CompleteSetup sets a password through a setup link.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - link: the link's secret.
	//   - typed: the new password.
	//   - confirm: the new password again.
	//
	// Returns:
	//   - auth.Identity: the account's identity.
	//   - error: [accounts.ErrLinkUsed], [accounts.ErrMismatch], an error
	//     from [password.Check], or a failed statement.
	CompleteSetup(ctx context.Context, link, typed, confirm secret.Secret) (auth.Identity, error)

	// NextStep decides what a local sign-in needs after the password.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//
	// Returns:
	//   - accounts.Step: nothing more, a code, or a new authenticator app.
	//   - error: a failed query.
	NextStep(ctx context.Context, subject string) (accounts.Step, error)

	// VerifyCode checks the second factor of a sign-in.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - typed: a code from the app or a recovery code.
	//
	// Returns:
	//   - factors.Used: which factor the code was.
	//   - error: [factors.ErrCode], an [*accounts.ThrottledError],
	//     [factors.ErrNoKey], or a failed query or statement.
	VerifyCode(ctx context.Context, subject, typed string) (factors.Used, error)

	// SignInWithPasskey signs in with a passkey alone.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - ceremony: the ceremony's session.
	//   - response: the browser's sign-in response, as JSON.
	//
	// Returns:
	//   - auth.Identity: the account's identity.
	//   - error: [accounts.ErrRefused], [factors.ErrPasskey], or a failed
	//     query or statement.
	SignInWithPasskey(ctx context.Context, ceremony, response []byte) (auth.Identity, error)

	// FinishPasskeyStep checks a passkey used after the account's password.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - ceremony: the ceremony's session.
	//   - response: the browser's sign-in response, as JSON.
	//
	// Returns:
	//   - error: [factors.ErrPasskey], or a failed query or statement.
	FinishPasskeyStep(ctx context.Context, subject string, ceremony, response []byte) error
}

// Deps are what authentication needs.
type Deps struct {
	// Auth signs users in with the identity provider, or is nil without
	// one.
	Auth Authenticator

	// Local signs users in to local accounts, or is nil without them.
	Local Local

	// Owner sets up gpsu's owner with the setup code, or is nil without
	// local accounts.
	Owner Owner

	// Factors adds an authenticator app before a sign-in finishes, or is nil
	// without local accounts.
	Factors Factors

	// Users decides who gets in and records their logins.
	Users Users

	// Audit records sign-ins and sign-outs.
	Audit Auditor

	// Sessions keeps web sessions.
	Sessions fiber.Storage

	// Log records failures to write the audit log.
	Log control.Logger

	// PublicURL is the URL users reach gpsu at.
	PublicURL *url.URL
}

// Authn authenticates requests. A browser is known by its session. A script
// is known by its bearer token.
type Authn struct {
	// deps are what it needs.
	deps Deps

	// sessions is the session middleware.
	sessions fiber.Handler

	// forgery is the CSRF middleware.
	forgery fiber.Handler

	// origin is gpsu's public URL without a path, such as
	// "https://gpsu.example". Forms come only from it.
	origin string
}

// Cookie and header names.
const (
	// sessionCookie names the session cookie.
	sessionCookie = "gpsu_session"

	// csrfHeader carries the CSRF token of a script's request.
	csrfHeader = "X-Csrf-Token"
)

// Lifetimes and limits.
const (
	// signInLimit is how many sign-in requests one client may make per
	// signInWindow.
	signInLimit = 30

	// signInWindow is the sign-in rate limit's window.
	signInWindow = time.Minute
)

// keyError is the log key of an error.
const keyError = "error"

// New returns authentication with its session and CSRF middleware. The
// cookies are secure when gpsu's public URL is HTTPS.
//
// Parameters:
//   - deps: what it needs.
//
// Returns:
//   - *Authn: the authentication.
func New(deps Deps) *Authn {
	secure := deps.PublicURL.Scheme == "https"

	// The session middleware's timeouts are the longest an admin may set.
	// The users' service ends each browser login at its own limits. It
	// reads them at each request.
	sessions, sessionStore := session.NewWithStore(session.Config{
		Storage:         deps.Sessions,
		Next:            hasBearer,
		Extractor:       extractors.FromCookie(sessionCookie),
		CookieSecure:    secure,
		CookieHTTPOnly:  true,
		CookieSameSite:  fiber.CookieSameSiteLaxMode,
		CookiePath:      "/",
		IdleTimeout:     signin.MaxIdleTimeout,
		AbsoluteTimeout: signin.MaxSessionLength,
	})

	signIn := &Authn{
		sessions: sessions, forgery: nil, origin: deps.PublicURL.Scheme + "://" + deps.PublicURL.Host, deps: deps,
	}

	signIn.forgery = csrf.New(csrf.Config{
		Session:        sessionStore,
		Next:           hasBearer,
		Extractor:      extractors.Chain(extractors.FromHeader(csrfHeader), extractors.FromForm(ui.CSRFField)),
		CookieSecure:   secure,
		CookieHTTPOnly: true,
		CookieSameSite: fiber.CookieSameSiteLaxMode,
		TrustedOrigins: []string{signIn.origin},
		IdleTimeout:    signin.MaxIdleTimeout,
		ErrorHandler:   signIn.refuseForgery,
	})

	return signIn
}

// Forgery returns the CSRF middleware. It refuses a browser's change without
// the session's token. Requests with a bearer token skip it.
//
// Returns:
//   - fiber.Handler: the middleware.
func (s *Authn) Forgery() fiber.Handler {
	return s.forgery
}

// Register installs the sign-in routes. How the command line signs in comes
// first. It sits outside the sessions and the CSRF guard because a command
// has neither. The routes that check a password or a provider's answer are
// rate limited per client. The pages are not. A signed-out tab that keeps
// reloading therefore cannot lock its user out.
//
// With local accounts, /login is the sign-in page and /oidc starts the
// provider's sign-in. With the provider alone, /login starts it directly.
//
// Parameters:
//   - router: where the routes go, such as /auth.
func (s *Authn) Register(router fiber.Router) {
	router.Get("/cli", s.cli)
	router.Use(refuseBearer, s.sessions, s.forgery)

	limited := limiter.New(limiter.Config{
		Max: signInLimit, Expiration: signInWindow,
		LimitReached: tooManySignIns,
	})

	if s.deps.Local != nil {
		router.Get("/login", s.signInPage)
		router.Post("/login", limited, s.passwordSignIn)
		router.Get("/setup/:secret", s.setupPage)
		router.Post("/setup/:secret", limited, s.completeSetup)
		router.Get("/verify", s.codePage)
		router.Post("/verify", limited, s.verifyCode)
		router.Get("/second-factor", s.addAppPage)
		router.Post("/second-factor", limited, s.addApp)
		router.Post("/second-factor/done", s.codesSaved)
	}

	if s.deps.Local != nil && s.deps.Factors != nil {
		router.Post("/passkey/begin", s.beginPasskeySignIn)
		router.Post("/passkey", limited, s.passkeySignIn)
		router.Post("/verify/passkey/begin", s.beginPasskeyStep)
		router.Post("/verify/passkey", limited, s.passkeyStep)
		router.Post("/second-factor/passkey/begin", s.beginPasskey)
		router.Post("/second-factor/passkey", limited, s.addPasskey)
	}

	if s.deps.Owner != nil {
		router.Get("/setup", s.ownerSetupPage)
		router.Post("/setup", limited, s.completeOwnerSetup)
	}

	// The provider's routes refuse while no provider is set. An admin can
	// set one while gpsu runs.
	if s.deps.Auth != nil {
		if s.deps.Local == nil {
			router.Get("/login", s.login)
		}

		router.Get("/oidc", s.login)
		router.Get("/callback", limited, s.callback)
	}

	router.Post("/logout", s.logout)
}

// Sessions returns the session middleware. Requests with a bearer token
// skip it.
//
// Returns:
//   - fiber.Handler: the middleware.
func (s *Authn) Sessions() fiber.Handler {
	return s.sessions
}

// now returns the current time.
//
// Returns:
//   - [time.Time]: the time.
func (*Authn) now() time.Time {
	return time.Now()
}

// providerSet reports whether an identity provider is set now.
//
// Returns:
//   - bool: true with a provider.
func (s *Authn) providerSet() bool {
	return s.deps.Auth != nil && s.deps.Auth.Enabled()
}

// tooManySignIns refuses a client over the sign-in limit. A refused form
// leads back to its page. The only limited page load is the identity
// provider's callback. Its address holds a code that was already used, so
// its page leads to sign in instead.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a [browser.Error] with status 429.
func tooManySignIns(c fiber.Ctx) error {
	if c.Method() == fiber.MethodGet {
		return errTooManyCallbacks
	}

	return errTooManySignIns
}
