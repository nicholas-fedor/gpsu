// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"errors"
	"fmt"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/factors"
	"github.com/nicholas-fedor/gpsu/internal/web/browser"
	"github.com/nicholas-fedor/gpsu/internal/web/ceremony"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// Messages of refused passkeys.
const (
	// passkeyRefused explains a passkey that didn't sign in.
	passkeyRefused = "Your passkey didn't sign you in. Try again, or use your password."

	// passkeyStepRefused explains a passkey that didn't finish a sign-in.
	passkeyStepRefused = "Your passkey didn't sign you in. Try again, or enter a code."

	// passkeyNotMade explains a passkey the device didn't make.
	passkeyNotMade = "Your device didn't make a passkey. Try again, or add an app."

	// passkeyBadName explains a passkey name that is empty or too long.
	passkeyBadName = "Enter a passkey name of 1 to 64 characters."
)

// addPasskey adds the passkey the browser made as the account's second
// factor. Its recovery codes show once before the sign-in finishes.
//
// Parameters:
//   - c: the request, with the passkey's name and the browser's answer.
//
// Returns:
//   - error: a failed statement, or a failure to draw the page.
func (s *Authn) addPasskey(c fiber.Ctx) error {
	waiting, ok := s.pendingOf(c, accounts.StepSetup)
	if !ok {
		return toSignIn(c)
	}

	codes, err := s.deps.Factors.AddPasskey(c.Context(), waiting.subject, c.FormValue("name"),
		ceremony.Take(c, ceremony.Register), []byte(c.FormValue("response")))

	switch {
	case errors.Is(err, factors.ErrPasskeyName):
		return s.drawAddApp(c, fiber.StatusBadRequest, waiting, passkeyBadName)
	case errors.Is(err, factors.ErrPasskey):
		return s.drawAddApp(c, fiber.StatusBadRequest, waiting, passkeyNotMade)
	case err != nil:
		return fmt.Errorf("add a passkey: %w", err)
	case len(codes) == 0:
		return s.finish(c, waiting)
	default:
	}

	return s.drawSaveCodes(c, codes)
}

// beginPasskey starts adding a passkey as a waiting sign-in's second
// factor.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 without a sign-in waiting to add one, a 404 when gpsu
//     cannot offer passkeys, or a failed query or statement.
func (s *Authn) beginPasskey(c fiber.Ctx) error {
	waiting, ok := s.pendingOf(c, accounts.StepSetup)
	if !ok {
		return fiber.ErrForbidden
	}

	started, err := s.deps.Factors.BeginPasskey(c.Context(), waiting.subject, accounts.Username(waiting.subject))

	return ceremony.Send(c, ceremony.Register, started, err)
}

// beginPasskeySignIn starts a sign-in with a passkey alone.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 when gpsu cannot offer passkeys.
func (s *Authn) beginPasskeySignIn(c fiber.Ctx) error {
	started, err := s.deps.Factors.BeginPasskeySignIn()

	return ceremony.Send(c, ceremony.SignIn, started, err)
}

// beginPasskeyStep starts using a passkey as a waiting sign-in's second
// step.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 without a sign-in waiting for its second step, a 404 when
//     gpsu cannot offer passkeys, or a failed query.
func (s *Authn) beginPasskeyStep(c fiber.Ctx) error {
	waiting, ok := s.pendingOf(c, accounts.StepCode)
	if !ok {
		return fiber.ErrForbidden
	}

	started, err := s.deps.Factors.BeginPasskeyStep(c.Context(), waiting.subject)
	if errors.Is(err, factors.ErrPasskey) {
		return fiber.ErrNotFound
	}

	return ceremony.Send(c, ceremony.Step, started, err)
}

// passkeySignIn signs in with a passkey alone. A refusal draws the sign-in
// page again.
//
// Parameters:
//   - c: the request, with the browser's answer and where to land.
//
// Returns:
//   - error: a 403 for a user without access, a failed query, or a failure
//     to keep the session or draw the page.
func (s *Authn) passkeySignIn(c fiber.Ctx) error {
	next := browser.LocalPath(c.FormValue("next"))

	identity, err := s.deps.Local.SignInWithPasskey(c.Context(), ceremony.Take(c, ceremony.SignIn),
		[]byte(c.FormValue("response")))
	if errors.Is(err, factors.ErrPasskey) || errors.Is(err, accounts.ErrRefused) {
		s.deps.Log.Warn(c.Context(), "Passkey sign-in refused", keyAddress, c.IP())

		return s.drawSignIn(c, fiber.StatusUnauthorized, &layout.SignInPage{
			Error: passkeyRefused, Wait: "", Username: "", Next: next, CSRFToken: "", Provider: "", Version: "",
			SetupPending: false, Passkeys: false,
		})
	}

	if err != nil {
		return fmt.Errorf("sign in with a passkey: %w", err)
	}

	return s.signIn(c, &identity, next)
}

// passkeyStep finishes a waiting sign-in with a passkey as its second step.
// A refusal draws the code page again.
//
// Parameters:
//   - c: the request, with the browser's answer.
//
// Returns:
//   - error: a 403 for a user without access, a failed query, or a failure
//     to keep the session or draw the page.
func (s *Authn) passkeyStep(c fiber.Ctx) error {
	waiting, ok := s.pendingOf(c, accounts.StepCode)
	if !ok {
		return toSignIn(c)
	}

	username := accounts.Username(waiting.subject)

	err := s.deps.Local.FinishPasskeyStep(c.Context(), waiting.subject, ceremony.Take(c, ceremony.Step),
		[]byte(c.FormValue("response")))
	if errors.Is(err, factors.ErrPasskey) {
		s.deps.Log.Warn(c.Context(), "Second factor refused", keyUser, username, keyAddress, c.IP())

		return s.drawCode(c, fiber.StatusUnauthorized, waiting, &layout.CodePage{
			Username: username, Error: passkeyStepRefused, Wait: "", App: false, Passkey: false, CSRFToken: "",
			Version: "",
		})
	}

	if err != nil {
		return fmt.Errorf("check a passkey: %w", err)
	}

	return s.finish(c, waiting)
}

// passkeysAvailable reports whether the sign-in pages offer passkeys.
//
// Returns:
//   - bool: true when gpsu can offer them.
func (s *Authn) passkeysAvailable() bool {
	return s.deps.Factors != nil && s.deps.Factors.PasskeysAvailable()
}
