// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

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
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// Session keys. Every value is a string. The session then needs no registered
// types. The session holds only the login's ID. Who the user is and what they
// may do are read from their record on every request.
const (
	keyLoginState    = "login.state"
	keyLoginNonce    = "login.nonce"
	keyLoginVerifier = "login.verifier"
	keyLoginNext     = "login.next"
	keyLoginIssuer   = "login.issuer"
	keyLoginID       = "user.login"
)

// Audit actions of sign-in.
const (
	actionSignIn  = "sign-in"
	actionSignOut = "sign-out"
)

// defaultNext is where a sign-in lands without a valid next path.
const defaultNext = "/"

// errNoLogin is a callback without a sign-in in progress.
var errNoLogin = fiber.NewError(fiber.StatusBadRequest, "no sign-in in progress")

// callback completes a browser sign-in and starts a fresh session for an
// allowed user. It then sends the browser on.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400, 401, 403, or 503 for a sign-in that fails.
func (s *Authn) callback(c fiber.Ctx) error {
	sessions := session.FromContext(c)

	login := auth.Login{
		URL: "", State: sessionString(sessions, keyLoginState), Nonce: sessionString(sessions, keyLoginNonce),
		Verifier: sessionString(sessions, keyLoginVerifier), Issuer: sessionString(sessions, keyLoginIssuer),
	}
	next := sessionString(sessions, keyLoginNext)

	for _, key := range []string{keyLoginState, keyLoginNonce, keyLoginVerifier, keyLoginNext, keyLoginIssuer} {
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

	return s.signIn(c, &identity, next)
}

// signIn records a verified sign-in and starts a fresh session for an
// allowed user. It then sends the browser on. The provider's callback and a
// local account's password both end here.
//
// Parameters:
//   - c: the request.
//   - identity: who the sign-in proved the user to be.
//   - next: where to land.
//
// Returns:
//   - error: a 403 for a user without access, or a failure to keep the
//     session.
func (s *Authn) signIn(c fiber.Ctx, identity *auth.Identity, next string) error {
	caller, err := s.deps.Users.SignIn(c.Context(), identity, clientOf(c))
	if err != nil {
		return accessError(err)
	}

	sessions := session.FromContext(c)

	// Sign-in gets a new session ID. An ID set before it is then worthless.
	err = sessions.Regenerate()
	if err != nil {
		return err
	}

	sessions.Set(keyLoginID, caller.LoginID)
	s.record(c.Context(), caller.User.Subject, actionSignIn, "", caller.User.Name)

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
func (s *Authn) login(c fiber.Ctx) error {
	login, err := s.deps.Auth.Begin(c.Context())
	if err != nil {
		return authError(err)
	}

	sessions := session.FromContext(c)
	sessions.Set(keyLoginState, login.State)
	sessions.Set(keyLoginNonce, login.Nonce)
	sessions.Set(keyLoginVerifier, login.Verifier)
	sessions.Set(keyLoginIssuer, login.Issuer)
	sessions.Set(keyLoginNext, safeNext(c.Query("next")))

	return c.Redirect().To(login.URL)
}

// logout ends the browser's session and its login. The sidebar's form gets
// the signed-out page. A script gets no content.
//
// Parameters:
//   - c: the request, with its CSRF token.
//
// Returns:
//   - error: a failure to end the session or write the page.
func (s *Authn) logout(c fiber.Ctx) error {
	sessions := session.FromContext(c)

	loginID := sessionString(sessions, keyLoginID)
	if loginID != "" {
		caller, err := s.deps.Users.Browser(c.Context(), loginID)
		if err == nil {
			err = s.deps.Users.RevokeLogin(c.Context(), caller.User.Subject, caller.User.Subject, loginID)
			s.record(c.Context(), caller.User.Subject, actionSignOut, "", caller.User.Name)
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

// signedOut answers a sign-out. The sidebar's form gets the signed-out page.
// A script gets no content.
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

	err := layout.SignedOut(version.Version).Render(c.Context(), c.Response().BodyWriter())
	if err != nil {
		return fmt.Errorf("render signed out: %w", err)
	}

	return nil
}

// record appends a user's action to the audit log. It logs a failure.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the user's subject.
//   - action: what they did.
//   - server: the server it concerns, or "".
//   - detail: context for it.
func (s *Authn) record(ctx context.Context, actor, action, server, detail string) {
	err := s.deps.Audit.Audit(ctx, store.Event{
		Time: s.now(), ID: 0, Actor: actor, Action: action, Server: server, Detail: detail,
	})
	if err != nil {
		s.deps.Log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}
}

// safeNext returns a sign-in's landing path when it is a path on this site.
// Otherwise it returns the default. Sign-in then never redirects elsewhere.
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
