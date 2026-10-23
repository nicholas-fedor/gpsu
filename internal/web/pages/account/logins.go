// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"fmt"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/version"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// revokeLogin ends one of the user's logins and their live streams.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a login that is not the user's, or a failed statement.
func (s *Page) revokeLogin(c fiber.Ctx) error {
	subject := subjectOf(c)

	err := s.deps.Users.RevokeLogin(c.Context(), subject, subject, c.Params("id"))
	if err != nil {
		return notFound(err, "revoke login")
	}

	s.deps.Live.Disconnect(subject)

	return changed(c, "login")
}

// signOutEverywhere ends every login and token the user has. That includes this
// browser's. It then shows the signed-out page.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to write.
func (s *Page) signOutEverywhere(c fiber.Ctx) error {
	subject := subjectOf(c)

	err := s.deps.Users.SignOutEverywhere(c.Context(), subject, subject)
	if err != nil {
		return notFound(err, "sign out everywhere")
	}

	s.deps.Live.Disconnect(subject)

	c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)

	err = layout.SignedOut(version.Version).Render(c.Context(), c.Response().BodyWriter())
	if err != nil {
		return fmt.Errorf("render signed-out page: %w", err)
	}

	return nil
}
