// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/csrf"
	"github.com/gofiber/fiber/v3/middleware/session"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// principalKey keys the signed-in user in a request's locals.
type principalKey struct{}

// Session keys. Every value is a string, so the session needs no registered
// types.
const (
	keyLoginState    = "login.state"
	keyLoginNonce    = "login.nonce"
	keyLoginVerifier = "login.verifier"
	keyLoginNext     = "login.next"
	keyUserSubject   = "user.subject"
	keyUserName      = "user.name"
	keyUserEmail     = "user.email"
	keyUserRole      = "user.role"
)

// Audit actions of sign-in.
const (
	actionSignIn  = "sign-in"
	actionSignOut = "sign-out"
)

// defaultNext is where a sign-in lands without a valid next path.
const defaultNext = "/api/v1/me"

// bearerScheme is the Authorization header's scheme for bearer tokens
// (RFC 6750 §2.1).
const bearerScheme = "bearer "

// Responses of failed authentication.
var (
	// errSignedOut is a request without a session or token.
	errSignedOut = fiber.NewError(fiber.StatusUnauthorized, "sign in first")

	// errBadToken is a token or callback that did not verify.
	errBadToken = fiber.NewError(fiber.StatusUnauthorized, "not authenticated")

	// errNoRole is a user in no mapped group.
	errNoRole = fiber.NewError(fiber.StatusForbidden, "no role for this user")

	// errForbidden is a user whose role does not allow the request.
	errForbidden = fiber.NewError(fiber.StatusForbidden, "not allowed for this role")

	// errUnavailable is an identity provider that could not be reached.
	errUnavailable = fiber.NewError(fiber.StatusServiceUnavailable, "identity provider unavailable")

	// errNoLogin is a callback without a sign-in in progress.
	errNoLogin = fiber.NewError(fiber.StatusBadRequest, "no sign-in in progress")
)

// authenticate finds the request's user: from the bearer token when there is
// an Authorization header, and from the session otherwise. A failed token is
// never retried with the session.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 401, 403, or 503 for a request without a valid user.
func (s *App) authenticate(c fiber.Ctx) error {
	header := c.Get(fiber.HeaderAuthorization)
	if header != "" {
		if len(header) <= len(bearerScheme) || !strings.EqualFold(header[:len(bearerScheme)], bearerScheme) {
			return errBadToken
		}

		principal, err := s.deps.Auth.Bearer(c.Context(), header[len(bearerScheme):])
		if err != nil {
			return authError(err)
		}

		fiber.Locals(c, principalKey{}, principal)

		return c.Next()
	}

	sessions := session.FromContext(c)
	if sessions == nil {
		return errSignedOut
	}

	subject := sessionString(sessions, keyUserSubject)
	role := sessionString(sessions, keyUserRole)

	if subject == "" || role == "" {
		return errSignedOut
	}

	name := sessionString(sessions, keyUserName)
	email := sessionString(sessions, keyUserEmail)

	fiber.Locals(c, principalKey{}, auth.Principal{Subject: subject, Name: name, Email: email, Role: auth.Role(role)})

	return c.Next()
}

// callback completes a browser sign-in, starts a fresh session for the user,
// and sends the browser on.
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

	principal, err := s.deps.Auth.Finish(c.Context(), login, c.Query("state"), c.Query("code"))
	if err != nil {
		return authError(err)
	}

	// A new session ID after sign-in, so an ID set before it is worthless.
	err = sessions.Regenerate()
	if err != nil {
		return err
	}

	sessions.Set(keyUserSubject, principal.Subject)
	sessions.Set(keyUserName, principal.Name)
	sessions.Set(keyUserEmail, principal.Email)
	sessions.Set(keyUserRole, string(principal.Role))

	s.record(c.Context(), principal, actionSignIn)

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

// logout ends the browser's session.
//
// Parameters:
//   - c: the request, with its CSRF token.
//
// Returns:
//   - error: a failure to end the session.
func (s *App) logout(c fiber.Ctx) error {
	sessions := session.FromContext(c)

	subject := sessionString(sessions, keyUserSubject)
	if subject != "" {
		name := sessionString(sessions, keyUserName)
		s.record(c.Context(), auth.Principal{Subject: subject, Name: name, Email: "", Role: ""}, actionSignOut)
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

	return c.SendStatus(fiber.StatusNoContent)
}

// record appends a user's sign-in or sign-out to the audit log.
//
// Parameters:
//   - ctx: cancellation.
//   - principal: the user.
//   - action: what they did.
func (s *App) record(ctx context.Context, principal auth.Principal, action string) {
	s.recordOn(ctx, principal.Subject, action, "", principal.Name)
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
	case errors.Is(err, auth.ErrNoRole):
		return errNoRole
	case errors.Is(err, auth.ErrUnauthenticated):
		return errBadToken
	default:
		return err
	}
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

// principalOf returns the request's user, set by authenticate.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - auth.Principal: the user.
func principalOf(c fiber.Ctx) auth.Principal {
	return fiber.Locals[auth.Principal](c, principalKey{})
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
		if !principalOf(c).Role.Allows(need) {
			return errForbidden
		}

		return c.Next()
	}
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
