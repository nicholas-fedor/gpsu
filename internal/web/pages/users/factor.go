// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"errors"
	"fmt"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/credentials"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	usersUI "github.com/nicholas-fedor/gpsu/internal/web/ui/users"
)

// removeFactors removes a user's app, passkeys, and recovery codes. The
// owner's account and the admin's own are refused with the reason.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for an unknown user, a failed statement, or a failure to
//     draw the page.
func (s *Page) removeFactors(c fiber.Ctx) error {
	subject, err := subjectParam(c)
	if err != nil {
		return err
	}

	err = s.deps.Accounts.RemoveUserFactors(c.Context(), authz.CallerOf(c).User.Subject, subject)

	refused, drawErr := s.refuseForOwner(c, subject, err)
	if refused {
		return drawErr
	}

	if errors.Is(err, accounts.ErrOwnFactors) {
		return s.draw(c, subject, fiber.StatusConflict, &outcome{
			notice: "", err: "Not removed. Remove your own second factors on My account.", confirm: "", link: nil,
		})
	}

	if err != nil {
		return fmt.Errorf("remove the second factors: %w", err)
	}

	return changed(c, subject, "factors")
}

// withSecondFactor adds a local account's second factors to its page. It
// asks to confirm removing them when the page asked and the admin may.
//
// Parameters:
//   - c: the request.
//   - page: the user's page, with its kind and protection set.
//   - view: the page's frame.
//   - confirm: the change the page asked to confirm, or "".
//
// Returns:
//   - error: a failed query.
func (s *Page) withSecondFactor(c fiber.Ctx, page *usersUI.User, view *frame.Page, confirm string) error {
	if s.deps.Factors == nil || page.Kind != usersUI.KindPassword {
		return nil
	}

	status, err := s.deps.Factors.Status(c.Context(), page.Subject)
	if err != nil {
		return fmt.Errorf("read the second factor: %w", err)
	}

	factor := credentials.SecondFactor(&status, &view.Preferences)

	page.SecondFactor = &factor

	page.RequiresSecondFactor, err = s.deps.Accounts.RequiresSecondFactor(c.Context(), page.Subject)
	if err != nil {
		return fmt.Errorf("read the second factor: %w", err)
	}

	if confirm == confirmRemoveFactors && status.Enabled() && !page.Self && !page.Protected {
		page.ConfirmRemoveFactors = &usersUI.Confirm{Effect: "", Actor: view.Caller.User.Name}
	}

	return nil
}
