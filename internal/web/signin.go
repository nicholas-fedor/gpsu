// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/csrf"
	"github.com/gofiber/fiber/v3/middleware/session"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/version"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// callerKey keys the request's user in its locals.
type callerKey struct{}

// Session keys. Every value is a string, so the session needs no registered
// types. The session holds only the login's ID: who the user is and what
// they may do are read from their record on every request.
const (
	keyLoginState    = "login.state"
	keyLoginNonce    = "login.nonce"
	keyLoginVerifier = "login.verifier"
	keyLoginNext     = "login.next"
	keyLoginID       = "user.login"
)

// Audit actions of sign-in.
const (
	actionSignIn  = "sign-in"
	actionSignOut = "sign-out"
)

// defaultNext is where a sign-in lands without a valid next path.
const defaultNext = "/"

// bearerScheme is the Authorization header's scheme for bearer tokens
// (RFC 6750 §2.1).
const bearerScheme = "bearer "

// maxUserAgent is the most of a User-Agent header kept with a login.
const maxUserAgent = 256

// Responses of failed authentication and authorization.
var (
	// errSignedOut is a request without a valid session or token.
	errSignedOut = fiber.NewError(fiber.StatusUnauthorized, "sign in first")

	// errBadToken is a token or callback that did not verify.
	errBadToken = fiber.NewError(fiber.StatusUnauthorized, "not authenticated")

	// errNoAccess is a user who is disabled or has no role.
	errNoAccess = fiber.NewError(fiber.StatusForbidden, "no access for this user")

	// errNotRegistered is a command-line token of a user who never signed in
	// with a browser.
	errNotRegistered = fiber.NewError(fiber.StatusForbidden, "sign in with a browser first")

	// errForbidden is a user whose role does not allow the request.
	errForbidden = fiber.NewError(fiber.StatusForbidden, "not allowed for this role")

	// errInteractive is a request a personal API token may not make.
	errInteractive = fiber.NewError(fiber.StatusForbidden, "not allowed with a personal API token")

	// errUnavailable is an identity provider that could not be reached.
	errUnavailable = fiber.NewError(fiber.StatusServiceUnavailable, "identity provider unavailable")

	// errNoLogin is a callback without a sign-in in progress.
	errNoLogin = fiber.NewError(fiber.StatusBadRequest, "no sign-in in progress")
)

// authenticate finds the request's user: from its token when there is an
// Authorization header, and from its session otherwise. A failed token is
// never retried with the session. Either way, the user's record decides
// whether they get in.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 401, 403, or 503 for a request without a valid user.
func (s *App) authenticate(c fiber.Ctx) error {
	header := c.Get(fiber.HeaderAuthorization)
	if header != "" {
		caller, err := s.bearer(c, header)
		if err != nil {
			return err
		}

		if caller.ReadOnly && !readOnlyAllows(c.Method()) {
			return errReadOnly
		}

		fiber.Locals(c, callerKey{}, caller)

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

	fiber.Locals(c, callerKey{}, caller)

	return c.Next()
}

// bearer decides a request by its bearer token: a personal API token, or a
// command-line client's access token.
//
// Parameters:
//   - c: the request.
//   - header: its Authorization header.
//
// Returns:
//   - users.Caller: the request's user.
//   - error: a 401, 403, or 503.
func (s *App) bearer(c fiber.Ctx, header string) (users.Caller, error) {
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

// callback completes a browser sign-in, starts a fresh session for an
// allowed user, and sends the browser on.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400, 401, 403, or 503 for a sign-in that fails.
func (s *App) callback(c fiber.Ctx) error {
	sessions := session.FromContext(c)

	login := auth.Login{
		URL: "", State: sessionString(sessions, keyLoginState), Nonce: sessionString(sessions, keyLoginNonce),
		Verifier: sessionString(sessions, keyLoginVerifier),
	}
	next := sessionString(sessions, keyLoginNext)

	for _, key := range []string{keyLoginState, keyLoginNonce, keyLoginVerifier, keyLoginNext} {
		sessions.Delete(key)
	}

	if login.State == "" {
		return errNoLogin
	}

	if c.Query("error") != "" {
		return errBadToken
	}

	identity, err := s.deps.Auth.Finish(c.Context(), login, c.Query("state"), c.Query("code"))
	if err != nil {
		return authError(err)
	}

	caller, err := s.deps.Users.SignIn(c.Context(), &identity, clientOf(c))
	if err != nil {
		return accessError(err)
	}

	// A new session ID after sign-in, so an ID set before it is worthless.
	err = sessions.Regenerate()
	if err != nil {
		return err
	}

	sessions.Set(keyLoginID, caller.LoginID)
	s.recordOn(c.Context(), caller.User.Subject, actionSignIn, "", caller.User.Name)

	return c.Redirect().To(safeNext(next))
}

// login starts a browser sign-in and sends the browser to the identity
// provider. The next query parameter is where to land afterwards.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 503 while the provider cannot be reached.
func (s *App) login(c fiber.Ctx) error {
	login, err := s.deps.Auth.Begin(c.Context())
	if err != nil {
		return authError(err)
	}

	sessions := session.FromContext(c)
	sessions.Set(keyLoginState, login.State)
	sessions.Set(keyLoginNonce, login.Nonce)
	sessions.Set(keyLoginVerifier, login.Verifier)
	sessions.Set(keyLoginNext, safeNext(c.Query("next")))

	return c.Redirect().To(login.URL)
}

// logout ends the browser's session and its login. The sidebar's form gets
// the signed-out page, and a script gets no content.
//
// Parameters:
//   - c: the request, with its CSRF token.
//
// Returns:
//   - error: a failure to end the session or write the page.
func (s *App) logout(c fiber.Ctx) error {
	sessions := session.FromContext(c)

	loginID := sessionString(sessions, keyLoginID)
	if loginID != "" {
		caller, err := s.deps.Users.Browser(c.Context(), loginID)
		if err == nil {
			err = s.deps.Users.RevokeLogin(c.Context(), caller.User.Subject, caller.User.Subject, loginID)
			s.recordOn(c.Context(), caller.User.Subject, actionSignOut, "", caller.User.Name)
		}

		if err != nil && !errors.Is(err, users.ErrSignedOut) && !errors.Is(err, users.ErrNoAccess) {
			return fmt.Errorf("sign out: %w", err)
		}
	}

	if handler := csrf.HandlerFromContext(c); handler != nil {
		err := handler.DeleteToken(c)
		if err != nil {
			return err
		}
	}

	err := sessions.Destroy()
	if err != nil {
		return err
	}

	return signedOut(c)
}

// signedOut answers a sign-out: the signed-out page for the sidebar's form,
// and no content for a script.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failure to write the page.
func signedOut(c fiber.Ctx) error {
	if !strings.HasPrefix(c.Get(fiber.HeaderContentType), fiber.MIMEApplicationForm) {
		return c.SendStatus(fiber.StatusNoContent)
	}

	c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)

	err := ui.SignedOut(version.Version).Render(c.Context(), c.Response().BodyWriter())
	if err != nil {
		return fmt.Errorf("render signed out: %w", err)
	}

	return nil
}

// recordOn appends a user's action to the audit log, logging a failure.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the user's subject.
//   - action: what they did.
//   - server: the server it concerns, or "".
//   - detail: context for it.
func (s *App) recordOn(ctx context.Context, actor, action, server, detail string) {
	err := s.deps.History.Audit(ctx, store.Event{
		Time: s.now(), Actor: actor, Action: action, Server: server, Detail: detail,
	})
	if err != nil {
		s.deps.Log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}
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
	case errors.Is(err, auth.ErrUnavailable):
		return errUnavailable
	case errors.Is(err, auth.ErrUnauthenticated):
		return errBadToken
	default:
		return err
	}
}

// callerOf returns the request's user, set by authenticate.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - users.Caller: the user.
func callerOf(c fiber.Ctx) users.Caller {
	return fiber.Locals[users.Caller](c, callerKey{})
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

// hasAuthorization reports a request carrying an Authorization header, which
// is judged by its token alone and so needs no session or CSRF token.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - bool: true when the header is present.
func hasAuthorization(c fiber.Ctx) bool {
	return c.Get(fiber.HeaderAuthorization) != ""
}

// requireInteractive refuses a request made with a personal API token, so a
// leaked token cannot make more tokens or manage users.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 for a personal API token.
func requireInteractive(c fiber.Ctx) error {
	if callerOf(c).Via == users.ViaToken {
		return errInteractive
	}

	return c.Next()
}

// requireRole refuses a user whose role does not allow what the route does.
//
// Parameters:
//   - need: the role required.
//
// Returns:
//   - fiber.Handler: the middleware.
func requireRole(need auth.Role) fiber.Handler {
	return func(c fiber.Ctx) error {
		if !callerOf(c).User.Role.Allows(need) {
			return errForbidden
		}

		return c.Next()
	}
}

// safeNext returns a sign-in's landing path when it is a path on this site,
// and the default otherwise, so sign-in never redirects elsewhere.
//
// Parameters:
//   - next: the requested path.
//
// Returns:
//   - string: a path on this site.
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n\t") {
		return defaultNext
	}

	parsed, err := url.Parse(next)
	if err != nil || parsed.IsAbs() || parsed.Host != "" {
		return defaultNext
	}

	return next
}

// sessionString reads a string from the session.
//
// Parameters:
//   - sessions: the request's session.
//   - key: the key.
//
// Returns:
//   - string: the value, or "" when it is missing or not a string.
func sessionString(sessions *session.Middleware, key string) string {
	value, ok := sessions.Get(key).(string)
	if !ok {
		return ""
	}

	return value
}
