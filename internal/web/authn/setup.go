// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/csrf"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/version"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// setupExpiry is how a setup link's expiry reads. A signed-out user has no
// time zone preference, so it names its zone.
const setupExpiry = "2006-01-02 15:04 MST"

// Refusals of a new password, as the setup page explains them.
var setupRefusals = []struct {
	// err is the refusal.
	err error

	// message explains it.
	message string
}{
	{err: accounts.ErrMismatch, message: "The passwords differ."},
	{err: password.ErrTooShort, message: "Use at least " + strconv.Itoa(password.MinLength) + " characters."},
	{err: password.ErrTooLong, message: "Use at most " + strconv.Itoa(password.MaxLength) + " characters."},
}

// completeSetup sets a password through a setup link. It then goes on to the
// second factor or signs the user in.
// A password the form refuses draws the page again with the reason.
//
// Parameters:
//   - c: the request, with its CSRF token.
//
// Returns:
//   - error: a failure to keep the session, a failed statement, or a failure
//     to draw the page.
func (s *Authn) completeSetup(c fiber.Ctx) error {
	link := secret.Secret(c.Params("secret"))

	identity, err := s.deps.Local.CompleteSetup(c.Context(), link, secret.Secret(c.FormValue("password")),
		secret.Secret(c.FormValue("confirm")))
	if errors.Is(err, accounts.ErrLinkUsed) {
		return drawGone(c)
	}

	for _, refusal := range setupRefusals {
		if errors.Is(err, refusal.err) {
			return s.drawSetup(c, fiber.StatusBadRequest, link, refusal.message)
		}
	}

	if err != nil {
		return fmt.Errorf("set up an account: %w", err)
	}

	return s.continueLocal(c, &identity, defaultNext)
}

// setupPage draws the page a setup link opens. A link that no longer works
// gets a page that says so.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query, or a failure to draw the page.
func (s *Authn) setupPage(c fiber.Ctx) error {
	return s.drawSetup(c, fiber.StatusOK, secret.Secret(c.Params("secret")), "")
}

// drawSetup writes the setup page of a link.
//
// Parameters:
//   - c: the request.
//   - status: the response's status.
//   - link: the link's secret.
//   - refusal: why the form was refused, or "".
//
// Returns:
//   - error: a failed query, or a failure to draw the page.
func (s *Authn) drawSetup(c fiber.Ctx, status int, link secret.Secret, refusal string) error {
	pending, err := s.deps.Local.Setup(c.Context(), link)
	if errors.Is(err, accounts.ErrLinkUsed) {
		return drawGone(c)
	}

	if err != nil {
		return fmt.Errorf("read a setup link: %w", err)
	}

	setNoStore(c, status)

	err = layout.Setup(&layout.SetupPage{
		Action: c.Path(), Username: pending.Username, Expires: pending.Expires.UTC().Format(setupExpiry),
		Error: refusal, CSRFToken: csrf.TokenFromContext(c), Version: version.Version,
	}).Render(c.Context(), c.Response().BodyWriter())
	if err != nil {
		return fmt.Errorf("render setup: %w", err)
	}

	return nil
}

// drawGone writes the page of a setup link that no longer works.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failure to draw the page.
func drawGone(c fiber.Ctx) error {
	setNoStore(c, fiber.StatusGone)

	err := layout.SetupGone(version.Version).Render(c.Context(), c.Response().BodyWriter())
	if err != nil {
		return fmt.Errorf("render setup gone: %w", err)
	}

	return nil
}

// setNoStore starts an HTML response that no cache keeps. A setup page's
// address holds its link's secret. The site's referrer policy keeps that
// address from other sites. The page leaves that policy as it is, because
// the CSRF check needs the origin it lets the browser send.
//
// Parameters:
//   - c: the request.
//   - status: the response's status.
func setNoStore(c fiber.Ctx, status int) {
	c.Status(status)
	c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)
	c.Set(fiber.HeaderCacheControl, "no-store")
}
