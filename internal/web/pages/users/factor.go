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

// removeApp removes a user's authenticator app and recovery codes. The
// owner's account and the admin's own are refused with the reason.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for an unknown user, a failed statement, or a failure to
//     draw the page.
func (s *Page) removeApp(c fiber.Ctx) error {
	subject, err := subjectParam(c)
	if err != nil {
		return err
	}

	err = s.deps.Accounts.RemoveUserApp(c.Context(), authz.CallerOf(c).User.Subject, subject)

	refused, drawErr := s.refuseForOwner(c, subject, err)
	if refused {
		return drawErr
	}

	if errors.Is(err, accounts.ErrOwnApp) {
		return s.draw(c, subject, fiber.StatusConflict, &outcome{
			notice: "", err: "Not removed. Remove your own app on My account.", confirm: "", link: nil,
		})
	}

	if err != nil {
		return fmt.Errorf("remove the authenticator app: %w", err)
	}

	return changed(c, subject, "app")
}

// withSecondFactor adds a local account's second factor to its page. It
// asks to confirm removing the app when the page asked and the admin may.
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

	if confirm == confirmRemoveApp && status.App && !page.Self && !page.Protected {
		page.ConfirmRemoveApp = &usersUI.Confirm{Effect: "", Actor: view.Caller.User.Name}
	}

	return nil
}
