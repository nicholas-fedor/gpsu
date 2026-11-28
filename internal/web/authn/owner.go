// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/csrf"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/owner"
	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/version"
	"github.com/nicholas-fedor/gpsu/internal/web/browser"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// Owner sets up gpsu's owner with the setup code from the log.
type Owner interface {
	// Pending reports that gpsu waits for its owner to be set up.
	//
	// Returns:
	//   - bool: true while a setup code works.
	Pending() bool

	// Complete sets up the owner's account with the setup code.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - setup: the code, the username, and the password.
	//
	// Returns:
	//   - auth.Identity: the owner's identity.
	//   - error: [owner.ErrDone], [owner.ErrCode], [accounts.ErrUsername],
	//     [accounts.ErrMismatch], [accounts.ErrTaken], a password error, or a
	//     failed statement.
	Complete(ctx context.Context, setup *owner.Setup) (auth.Identity, error)
}

// ownerRefusals explain each refused setup on the page.
var ownerRefusals = []struct {
	// err is the refusal.
	err error

	// message explains it.
	message string
}{
	{err: owner.ErrCode, message: "That setup code is wrong. Use the latest code in gpsu's log."},
	{err: accounts.ErrUsername, message: "Use lowercase letters, digits, dots, dashes, and underscores."},
	{err: accounts.ErrTaken, message: "Another user has that username."},
	{err: accounts.ErrMismatch, message: "The passwords don't match."},
	{err: password.ErrTooShort, message: "Use at least " + strconv.Itoa(password.MinLength) + " characters."},
	{err: password.ErrTooLong, message: "Use at most " + strconv.Itoa(password.MaxLength) + " characters."},
}

// completeOwnerSetup makes gpsu's owner from the setup form. It then goes on
// to adding their authenticator app or signs them in.
// A setup after gpsu has an owner goes to the sign-in page.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to write.
func (s *Authn) completeOwnerSetup(c fiber.Ctx) error {
	username := c.FormValue("username")

	identity, err := s.deps.Owner.Complete(c.Context(), &owner.Setup{
		Code: secret.Secret(c.FormValue("code")), Password: secret.Secret(c.FormValue("password")),
		Confirm: secret.Secret(c.FormValue("confirm")), Username: username, Name: "",
	})
	if errors.Is(err, owner.ErrDone) {
		return c.Redirect().Status(fiber.StatusSeeOther).To(layout.SignInPath)
	}

	for _, refusal := range ownerRefusals {
		if errors.Is(err, refusal.err) {
			if errors.Is(err, owner.ErrCode) {
				s.deps.Log.Warn(c.Context(), "Setup code refused", keyAddress, c.IP())
			}

			return s.drawOwnerSetup(c, fiber.StatusBadRequest, username, refusal.message)
		}
	}

	if err != nil {
		return fmt.Errorf("set up the owner: %w", err)
	}

	return s.continueLocal(c, &identity, browser.Home)
}

// drawOwnerSetup writes the setup page.
//
// Parameters:
//   - c: the request.
//   - status: the response's status.
//   - username: the username typed before, or "".
//   - refusal: why the form was refused, or "".
//
// Returns:
//   - error: a failure to draw the page.
func (*Authn) drawOwnerSetup(c fiber.Ctx, status int, username, refusal string) error {
	browser.StartPrivatePage(c, status)

	err := layout.OwnerSetup(&layout.OwnerSetupPage{
		Error: refusal, Username: username, CSRFToken: csrf.TokenFromContext(c), Version: version.Version,
	}).Render(c.Context(), c.Response().BodyWriter())
	if err != nil {
		return fmt.Errorf("render owner setup: %w", err)
	}

	return nil
}

// ownerSetupPage draws the setup page while setup waits. Otherwise it goes to
// the sign-in page.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failure to redirect or draw.
func (s *Authn) ownerSetupPage(c fiber.Ctx) error {
	if !s.deps.Owner.Pending() {
		return c.Redirect().Status(fiber.StatusSeeOther).To(layout.SignInPath)
	}

	return s.drawOwnerSetup(c, fiber.StatusOK, "", "")
}
