// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/csrf"
	"github.com/gofiber/fiber/v3/middleware/session"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/version"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// Log keys of password sign-ins.
const (
	// keyUser is the username of a sign-in.
	keyUser = "user"

	// keyAddress is the client's address.
	keyAddress = "address"
)

// unknownUser stands in for a username that names no account in the log.
const unknownUser = "(unknown)"

// defaultProvider names an identity provider that has no name of its own.
const defaultProvider = "single sign-on"

// refusedMessage explains a refused password sign-in without saying which
// part was wrong.
const refusedMessage = "Wrong username or password."

// passwordSignIn checks a local account's username and password. A match
// goes on to the second factor or signs in. A refusal draws the page again with the username kept.
//
// Parameters:
//   - c: the request, with its CSRF token.
//
// Returns:
//   - error: a 403 for an account without access, or a failure to keep the
//     session or draw the page.
func (s *Authn) passwordSignIn(c fiber.Ctx) error {
	username := c.FormValue("username")
	next := safeNext(c.FormValue("next"))

	identity, err := s.deps.Local.SignIn(c.Context(), username, secret.Secret(c.FormValue("password")))

	var throttled *accounts.ThrottledError

	switch {
	case errors.As(err, &throttled):
		s.deps.Log.Warn(c.Context(), "Sign-in throttled",
			keyUser, s.loggedName(c.Context(), username), keyAddress, c.IP())
		setRetryAfter(c, throttled.Wait)

		return s.drawSignIn(c, fiber.StatusTooManyRequests, &layout.SignInPage{
			Error: "", Wait: waitText(throttled.Wait), Username: username, Next: next, CSRFToken: "", Provider: "",
			Version: "", SetupPending: false, Passkeys: false,
		})
	case errors.Is(err, accounts.ErrRefused):
		s.deps.Log.Warn(c.Context(), "Sign-in refused",
			keyUser, s.loggedName(c.Context(), username), keyAddress, c.IP())

		return s.drawSignIn(c, fiber.StatusUnauthorized, &layout.SignInPage{
			Error: refusedMessage, Wait: "", Username: username, Next: next, CSRFToken: "", Provider: "", Version: "",
			SetupPending: false, Passkeys: false,
		})
	case err != nil:
		return fmt.Errorf("sign in: %w", err)
	default:
	}

	return s.continueLocal(c, &identity, next)
}

// signInPage draws the sign-in page. A browser already signed in goes on.
//
// Parameters:
//   - c: the request. Its next query parameter is where to land.
//
// Returns:
//   - error: a failure to draw the page.
func (s *Authn) signInPage(c fiber.Ctx) error {
	next := safeNext(c.Query("next"))

	loginID := sessionString(session.FromContext(c), keyLoginID)
	if loginID != "" {
		_, err := s.deps.Users.Browser(c.Context(), loginID)
		if err == nil {
			return c.Redirect().To(next)
		}
	}

	return s.drawSignIn(c, fiber.StatusOK, &layout.SignInPage{
		Error: "", Wait: "", Username: "", Next: next, CSRFToken: "", Provider: "", Version: "", SetupPending: false,
		Passkeys: false,
	})
}

// drawSignIn writes the sign-in page.
//
// Parameters:
//   - c: the request.
//   - status: the response's status.
//   - page: the page, whose token, provider, and version are filled in here.
//
// Returns:
//   - error: a failure to draw the page.
func (s *Authn) drawSignIn(c fiber.Ctx, status int, page *layout.SignInPage) error {
	page.CSRFToken = csrf.TokenFromContext(c)
	page.Version = version.Version
	page.SetupPending = s.deps.Owner != nil && s.deps.Owner.Pending()
	page.Passkeys = s.passkeysAvailable()

	if s.providerSet() {
		page.Provider = s.deps.Auth.Name()
		if page.Provider == "" {
			page.Provider = defaultProvider
		}
	}

	c.Status(status)
	c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)
	c.Set(fiber.HeaderCacheControl, "no-store")

	err := layout.SignIn(page).Render(c.Context(), c.Response().BodyWriter())
	if err != nil {
		return fmt.Errorf("render sign-in: %w", err)
	}

	return nil
}

// loggedName returns a username for the log. A username that names no
// account is left out. It may be a password typed in the wrong field.
//
// Parameters:
//   - ctx: cancellation.
//   - username: the username, as typed.
//
// Returns:
//   - string: the username, or a stand-in.
func (s *Authn) loggedName(ctx context.Context, username string) string {
	if !s.deps.Local.Known(ctx, username) {
		return unknownUser
	}

	return username
}

// setRetryAfter tells a throttled client how many whole seconds to wait.
//
// Parameters:
//   - c: the request.
//   - wait: the wait.
func setRetryAfter(c fiber.Ctx, wait time.Duration) {
	c.Set(fiber.HeaderRetryAfter, strconv.Itoa(int(math.Ceil(wait.Seconds()))))
}

// waitText says how long a throttled username waits. It counts in whole
// seconds or minutes rounded up.
//
// Parameters:
//   - wait: the wait.
//
// Returns:
//   - string: the wait, such as "30 seconds" or "2 minutes".
func waitText(wait time.Duration) string {
	if wait <= time.Minute {
		seconds := max(int(math.Ceil(wait.Seconds())), 1)
		if seconds == 1 {
			return "1 second"
		}

		return strconv.Itoa(seconds) + " seconds"
	}

	minutes := int(math.Ceil(wait.Minutes()))

	return strconv.Itoa(minutes) + " minutes"
}
