// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"errors"
	"net/url"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/session"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
)

// bearerScheme is the Authorization header's scheme for bearer tokens
// (RFC 6750 §2.1).
const bearerScheme = "bearer "

// maxUserAgent is the most of a User-Agent header kept with a login.
const maxUserAgent = 256

// htmx headers.
const (
	// headerHXRequest marks a request htmx made.
	headerHXRequest = "HX-Request"

	// headerHXCurrentURL is the page htmx made the request from.
	headerHXCurrentURL = "HX-Current-URL"

	// headerHXRedirect tells htmx to load another page in place of the
	// current one.
	headerHXRedirect = "HX-Redirect"
)

// Responses of failed authentication and authorization.
var (
	// errSignedOut is a request without a valid session or token.
	errSignedOut = fiber.NewError(fiber.StatusUnauthorized, "sign in first")

	// errBrowserOnly is a bearer token on a page or a sign-in route. Only the
	// API reads tokens.
	errBrowserOnly = fiber.NewError(fiber.StatusUnauthorized,
		"tokens work only with the API under /api/v1. Sign in with a browser for the pages")

	// errBadToken is a token or callback that did not verify.
	errBadToken = fiber.NewError(fiber.StatusUnauthorized, "not authenticated")

	// errNoProvider reports a provider sign-in while no provider is set.
	errNoProvider = fiber.NewError(fiber.StatusNotFound, "no identity provider is set")

	// errNoAccess is a user who is disabled or has no role.
	errNoAccess = fiber.NewError(fiber.StatusForbidden, "no access for this user")

	// errNotRegistered is a command-line token of a user who never signed in
	// with a browser.
	errNotRegistered = fiber.NewError(fiber.StatusForbidden, "sign in with a browser first")

	// errUnavailable is an identity provider that could not be reached.
	errUnavailable = fiber.NewError(fiber.StatusServiceUnavailable, "identity provider unavailable")
)

// Authenticate finds the request's user. It uses the token when there is a
// bearer token. Otherwise it uses the session, even with other credentials
// such as a proxy's basic authentication. A failed token is never retried
// with the session. Either way, the user's record decides whether they get
// in.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 401, 403, or 503 for a request without a valid user.
func (s *Authn) Authenticate(c fiber.Ctx) error {
	if hasBearer(c) {
		caller, err := s.bearer(c, c.Get(fiber.HeaderAuthorization))
		if err != nil {
			return err
		}

		if caller.ReadOnly && !authz.ReadOnlyAllows(c.Method()) {
			return authz.ErrReadOnly
		}

		authz.SetCaller(c, &caller)

		return c.Next()
	}

	sessions := session.FromContext(c)
	if sessions == nil {
		return errSignedOut
	}

	loginID := sessionString(sessions, keyLoginID)
	if loginID == "" {
		return errSignedOut
	}

	caller, err := s.deps.Users.Browser(c.Context(), loginID)
	if err != nil {
		return accessError(err)
	}

	authz.SetCaller(c, &caller)

	return c.Next()
}

// bearer decides a request by its bearer token. That is a personal API token
// or a command-line client's access token.
//
// Parameters:
//   - c: the request.
//   - header: its Authorization header.
//
// Returns:
//   - users.Caller: the request's user.
//   - error: a 401, 403, or 503.
func (s *Authn) bearer(c fiber.Ctx, header string) (users.Caller, error) {
	if len(header) <= len(bearerScheme) || !strings.EqualFold(header[:len(bearerScheme)], bearerScheme) {
		return users.Caller{}, errBadToken
	}

	raw := header[len(bearerScheme):]

	if strings.HasPrefix(raw, users.TokenPrefix) {
		caller, err := s.deps.Users.Token(c.Context(), raw)
		if err != nil {
			return users.Caller{}, accessError(err)
		}

		return caller, nil
	}

	if !s.providerSet() {
		return users.Caller{}, errBadToken
	}

	identity, err := s.deps.Auth.Bearer(c.Context(), raw)
	if err != nil {
		return users.Caller{}, authError(err)
	}

	caller, err := s.deps.Users.CLI(c.Context(), &identity, clientOf(c))
	if err != nil {
		return users.Caller{}, accessError(err)
	}

	return caller, nil
}

// SignedIn lets a browser with a session through to a page. It sends one
// without a session to sign in. Afterwards it sends that browser back to the
// page.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 401 for a bearer token or for a signed-out request htmx made,
//     a 403 for a user without access, or a failed query.
func (s *Authn) SignedIn(c fiber.Ctx) error {
	if hasBearer(c) {
		return errBrowserOnly
	}

	loginID := sessionString(session.FromContext(c), keyLoginID)
	if loginID == "" {
		return signInFirst(c)
	}

	caller, err := s.deps.Users.Browser(c.Context(), loginID)
	if errors.Is(err, users.ErrSignedOut) {
		return signInFirst(c)
	}

	if err != nil {
		return accessError(err)
	}

	authz.SetCaller(c, &caller)

	return c.Next()
}

// signInFirst sends a signed-out browser to sign in. A page load is
// redirected. A request htmx made gets a 401 instead. Its HX-Redirect header
// sends the whole page to sign in. A redirect would land a live stream's
// reconnect on the sign-in page. That answer looks like a stream that
// connected. The stream would then reconnect at once and keep doing so.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 401 for a request htmx made, or the redirect's failure.
func signInFirst(c fiber.Ctx) error {
	if c.Get(headerHXRequest) != "true" {
		return c.Redirect().To(signInLink(c.OriginalURL()))
	}

	page := "/"

	current, err := url.Parse(c.Get(headerHXCurrentURL))
	if err == nil && current.Path != "" {
		page = current.RequestURI()
	}

	c.Set(headerHXRedirect, signInLink(safeNext(page)))

	return errSignedOut
}

// signInLink returns the sign-in page that sends the browser back to a page.
//
// Parameters:
//   - next: the page.
//
// Returns:
//   - string: the link.
func signInLink(next string) string {
	return "/auth/login?next=" + url.QueryEscape(next)
}

// accessError maps an access decision to its response.
//
// Parameters:
//   - err: the decision's error.
//
// Returns:
//   - error: the response's error.
func accessError(err error) error {
	switch {
	case errors.Is(err, users.ErrSignedOut):
		return errSignedOut
	case errors.Is(err, users.ErrNoAccess):
		return errNoAccess
	case errors.Is(err, users.ErrNotRegistered):
		return errNotRegistered
	default:
		return err
	}
}

// authError maps a sign-in or token failure to its response.
//
// Parameters:
//   - err: the failure.
//
// Returns:
//   - error: the response's error.
func authError(err error) error {
	switch {
	case errors.Is(err, auth.ErrNoProvider):
		return errNoProvider
	case errors.Is(err, auth.ErrUnavailable):
		return errUnavailable
	case errors.Is(err, auth.ErrUnauthenticated):
		return errBadToken
	default:
		return err
	}
}

// clientOf describes the request's client for its login.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - users.Client: the client.
func clientOf(c fiber.Ctx) users.Client {
	agent := c.Get(fiber.HeaderUserAgent)
	if len(agent) > maxUserAgent {
		agent = agent[:maxUserAgent]
	}

	agent = strings.ToValidUTF8(agent, "")

	return users.Client{UserAgent: agent, Address: c.IP()}
}

// hasBearer reports a request carrying a bearer token. Such a request is
// judged by its token alone. It needs no session or CSRF token. A browser
// never sends a bearer token on its own. It does resend credentials such as
// a proxy's basic authentication, so those still need the session and its
// CSRF token.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - bool: true when the Authorization header names the bearer scheme.
func hasBearer(c fiber.Ctx) bool {
	scheme, _, _ := strings.Cut(strings.TrimSpace(c.Get(fiber.HeaderAuthorization)), " ")

	return strings.EqualFold(scheme, strings.TrimSpace(bearerScheme))
}

// refuseBearer refuses a bearer token on a route that serves browsers.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 401 for a bearer token, or what the route returns.
func refuseBearer(c fiber.Ctx) error {
	if hasBearer(c) {
		return errBrowserOnly
	}

	return c.Next()
}
