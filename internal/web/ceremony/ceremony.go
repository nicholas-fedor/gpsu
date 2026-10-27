// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ceremony

import (
	"errors"
	"fmt"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/session"

	"github.com/nicholas-fedor/gpsu/internal/factors"
)

// Kinds of ceremonies. Each waits under its own session key.
const (
	// Register adds a passkey.
	Register = "passkey.register"

	// SignIn signs in with a passkey alone.
	SignIn = "passkey.sign-in"

	// Step uses a passkey after the password.
	Step = "passkey.step"
)

// Send keeps a ceremony's session and sends its options to the browser as
// JSON.
//
// Parameters:
//   - c: the request, behind the session middleware.
//   - kind: the ceremony's kind, such as [Register].
//   - started: the ceremony.
//   - err: the failure to start it, or nil.
//
// Returns:
//   - error: a 404 when gpsu cannot offer passkeys, or err.
func Send(c fiber.Ctx, kind string, started factors.Ceremony, err error) error {
	if errors.Is(err, factors.ErrNoPasskeys) {
		return fiber.ErrNotFound
	}

	if err != nil {
		return fmt.Errorf("begin a passkey ceremony: %w", err)
	}

	session.FromContext(c).Set(kind, string(started.Session))

	c.Set(fiber.HeaderCacheControl, "no-store")
	c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)

	return c.Send(started.Options)
}

// Take returns a ceremony's session and forgets it.
//
// Parameters:
//   - c: the request, behind the session middleware.
//   - kind: the ceremony's kind, such as [Register].
//
// Returns:
//   - []byte: the ceremony's session, or nil for none.
func Take(c fiber.Ctx, kind string) []byte {
	sessions := session.FromContext(c)

	kept, found := sessions.Get(kind).(string)
	sessions.Delete(kind)

	if !found || kept == "" {
		return nil
	}

	return []byte(kept)
}
