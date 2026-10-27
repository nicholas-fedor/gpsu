// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/csrf"
	"github.com/gofiber/fiber/v3/middleware/session"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/factors"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/version"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// Factors adds an authenticator app before a sign-in finishes.
// [factors.Service] implements it.
type Factors interface {
	// Begin returns the secret of an app to add.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - account: names the account in the app.
	//
	// Returns:
	//   - factors.Enrollment: the secret and its key URI.
	//   - error: [factors.ErrNoKey], [factors.ErrEnrolled], or a failed
	//     statement.
	Begin(ctx context.Context, subject, account string) (factors.Enrollment, error)

	// Confirm adds the app that waits with a code from it.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - typed: a code from the app.
	//
	// Returns:
	//   - []secret.Secret: the account's new recovery codes.
	//   - error: [factors.ErrCode], [factors.ErrNotPending], or a failed
	//     statement.
	Confirm(ctx context.Context, subject, typed string) ([]secret.Secret, error)
}

// pending is a local sign-in that waits for its second factor.
type pending struct {
	// subject is the account's user.
	subject string

	// name is the user's display name.
	name string

	// next is where to land after the sign-in.
	next string
}

// Session keys of a sign-in that waits for its second factor.
const (
	keyPendingSubject = "pending.subject"
	keyPendingName    = "pending.name"
	keyPendingNext    = "pending.next"
	keyPendingStep    = "pending.step"
	keyPendingUntil   = "pending.until"
)

// stepSaveCodes is the step after a new app: saving its recovery codes.
const stepSaveCodes accounts.Step = "save-codes"

// pendingFor is how long a sign-in waits for its second factor.
const pendingFor = 10 * time.Minute

// Messages of refused codes.
const (
	// wrongCode explains a refused code.
	wrongCode = "That code is wrong or was already used. Enter the newest code from your app."

	// noSealKey explains a code gpsu cannot check.
	noSealKey = "gpsu can't check codes without its seal key. Restore the seal key and try again."
)

// pendingKeys are every session key of a sign-in that waits.
var pendingKeys = []string{keyPendingSubject, keyPendingName, keyPendingNext, keyPendingStep, keyPendingUntil}

// addApp adds the app that waits with a code from it. A right code shows the
// recovery codes. A wrong one draws the setup page again with the same key.
//
// Parameters:
//   - c: the request, with its CSRF token.
//
// Returns:
//   - error: a failed statement, or a failure to draw the page.
func (s *Authn) addApp(c fiber.Ctx) error {
	waiting, ok := s.pendingOf(c, accounts.StepSetup)
	if !ok {
		return toSignIn(c)
	}

	codes, err := s.deps.Factors.Confirm(c.Context(), waiting.subject, c.FormValue("code"))

	switch {
	case errors.Is(err, factors.ErrCode):
		return s.drawAddApp(c, fiber.StatusBadRequest, waiting, wrongCode)
	case errors.Is(err, factors.ErrNotPending):
		return c.Redirect().Status(fiber.StatusSeeOther).To("/auth/second-factor")
	case err != nil:
		return fmt.Errorf("add an authenticator app: %w", err)
	default:
	}

	session.FromContext(c).Set(keyPendingStep, string(stepSaveCodes))

	shown := make([]string, 0, len(codes))
	for _, code := range codes {
		shown = append(shown, code.Reveal())
	}

	setNoStore(c, fiber.StatusOK)

	err = layout.SaveCodes(&layout.SaveCodesPage{
		Codes: shown, CSRFToken: csrf.TokenFromContext(c), Version: version.Version,
	}).Render(c.Context(), c.Response().BodyWriter())
	if err != nil {
		return fmt.Errorf("render recovery codes: %w", err)
	}

	return nil
}

// addAppPage draws the page that adds an authenticator app.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to draw the page.
func (s *Authn) addAppPage(c fiber.Ctx) error {
	waiting, ok := s.pendingOf(c, accounts.StepSetup)
	if !ok {
		return toSignIn(c)
	}

	return s.drawAddApp(c, fiber.StatusOK, waiting, "")
}

// codePage draws the page that asks for a code.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failure to draw the page.
func (s *Authn) codePage(c fiber.Ctx) error {
	waiting, ok := s.pendingOf(c, accounts.StepCode)
	if !ok {
		return toSignIn(c)
	}

	return drawCode(c, fiber.StatusOK, &layout.CodePage{
		Username: accounts.Username(waiting.subject), Error: "", Wait: "", CSRFToken: "", Version: "",
	})
}

// codesSaved finishes a sign-in after the user saved their recovery codes.
//
// Parameters:
//   - c: the request, with its CSRF token.
//
// Returns:
//   - error: a 403 for a user without access, or a failure to keep the
//     session.
func (s *Authn) codesSaved(c fiber.Ctx) error {
	waiting, ok := s.pendingOf(c, stepSaveCodes)
	if !ok {
		return toSignIn(c)
	}

	return s.finish(c, waiting)
}

// continueLocal goes on from a local account's password. A sign-in that
// needs no second factor signs in. Otherwise the session waits up to 10
// minutes for the code or the new app. It gets a new ID first. A session ID
// planted before the password then cannot add its own app.
//
// Parameters:
//   - c: the request.
//   - identity: the account's identity.
//   - next: where to land.
//
// Returns:
//   - error: a 403 for a user without access, a failed query, or a failure
//     to keep the session.
func (s *Authn) continueLocal(c fiber.Ctx, identity *auth.Identity, next string) error {
	step, err := s.deps.Local.NextStep(c.Context(), identity.Subject)
	if err != nil {
		return fmt.Errorf("sign in: %w", err)
	}

	page := "/auth/verify"

	switch step {
	case accounts.StepDone:
		return s.signIn(c, identity, next)
	case accounts.StepSetup:
		page = "/auth/second-factor"
	default:
	}

	sessions := session.FromContext(c)

	err = sessions.Regenerate()
	if err != nil {
		return err
	}

	sessions.Set(keyPendingSubject, identity.Subject)
	sessions.Set(keyPendingName, identity.Name)
	sessions.Set(keyPendingNext, safeNext(next))
	sessions.Set(keyPendingStep, string(step))
	sessions.Set(keyPendingUntil, strconv.FormatInt(s.now().Add(pendingFor).Unix(), 10))

	return c.Redirect().Status(fiber.StatusSeeOther).To(page)
}

// verifyCode checks the code of a sign-in that waits. A right code signs in.
// A wrong one draws the page again.
//
// Parameters:
//   - c: the request, with its CSRF token.
//
// Returns:
//   - error: a 403 for a user without access, a failed query, or a failure
//     to keep the session or draw the page.
func (s *Authn) verifyCode(c fiber.Ctx) error {
	waiting, ok := s.pendingOf(c, accounts.StepCode)
	if !ok {
		return toSignIn(c)
	}

	username := accounts.Username(waiting.subject)
	page := &layout.CodePage{Username: username, Error: "", Wait: "", CSRFToken: "", Version: ""}

	_, err := s.deps.Local.VerifyCode(c.Context(), waiting.subject, c.FormValue("code"))

	var throttled *accounts.ThrottledError

	switch {
	case errors.As(err, &throttled):
		s.deps.Log.Warn(c.Context(), "Second factor throttled", keyUser, username, keyAddress, c.IP())
		setRetryAfter(c, throttled.Wait)

		page.Wait = waitText(throttled.Wait)

		return drawCode(c, fiber.StatusTooManyRequests, page)
	case errors.Is(err, factors.ErrCode):
		s.deps.Log.Warn(c.Context(), "Second factor refused", keyUser, username, keyAddress, c.IP())

		page.Error = wrongCode

		return drawCode(c, fiber.StatusUnauthorized, page)
	case errors.Is(err, factors.ErrNoKey):
		page.Error = noSealKey

		return drawCode(c, fiber.StatusServiceUnavailable, page)
	case err != nil:
		return fmt.Errorf("check a second factor: %w", err)
	default:
	}

	return s.finish(c, waiting)
}

// drawAddApp writes the page that adds an authenticator app. It shows the
// key that waits. An app added from another tab meanwhile goes to the code
// page instead.
//
// Parameters:
//   - c: the request.
//   - status: the response's status.
//   - waiting: the sign-in.
//   - refusal: why the code was refused, or "".
//
// Returns:
//   - error: a failed statement, or a failure to draw the page.
func (s *Authn) drawAddApp(c fiber.Ctx, status int, waiting *pending, refusal string) error {
	enrollment, err := s.deps.Factors.Begin(c.Context(), waiting.subject, accounts.Username(waiting.subject))
	if errors.Is(err, factors.ErrEnrolled) {
		session.FromContext(c).Set(keyPendingStep, string(accounts.StepCode))

		return c.Redirect().Status(fiber.StatusSeeOther).To("/auth/verify")
	}

	if err != nil {
		return fmt.Errorf("add an authenticator app: %w", err)
	}

	setNoStore(c, status)

	err = layout.AddApp(&layout.AddAppPage{
		URI: enrollment.URI.Reveal(), Key: enrollment.Secret.Reveal(), Error: refusal,
		CSRFToken: csrf.TokenFromContext(c), Version: version.Version,
	}).Render(c.Context(), c.Response().BodyWriter())
	if err != nil {
		return fmt.Errorf("render add app: %w", err)
	}

	return nil
}

// finish ends the wait and signs the user in.
//
// Parameters:
//   - c: the request.
//   - waiting: the sign-in.
//
// Returns:
//   - error: a 403 for a user without access, or a failure to keep the
//     session.
func (s *Authn) finish(c fiber.Ctx, waiting *pending) error {
	forgetPending(session.FromContext(c))

	return s.signIn(c, &auth.Identity{
		IssuedAt: s.now(), Expires: time.Time{}, Subject: waiting.subject, Issuer: auth.LocalIssuer,
		Name: waiting.name, Email: "", GroupRole: "", LoginKey: "",
	}, waiting.next)
}

// pendingOf returns the session's sign-in when it waits at a step. A wait
// past its 10 minutes ends.
//
// Parameters:
//   - c: the request.
//   - step: the step the page serves.
//
// Returns:
//   - *pending: the sign-in.
//   - bool: false without a sign-in waiting at that step.
func (s *Authn) pendingOf(c fiber.Ctx, step accounts.Step) (*pending, bool) {
	sessions := session.FromContext(c)

	until, err := strconv.ParseInt(sessionString(sessions, keyPendingUntil), 10, 64)
	if err != nil || !s.now().Before(time.Unix(until, 0)) {
		forgetPending(sessions)

		return nil, false
	}

	if sessionString(sessions, keyPendingStep) != string(step) {
		return nil, false
	}

	return &pending{
		subject: sessionString(sessions, keyPendingSubject), name: sessionString(sessions, keyPendingName),
		next: sessionString(sessions, keyPendingNext),
	}, true
}

// drawCode writes the page that asks for a code.
//
// Parameters:
//   - c: the request.
//   - status: the response's status.
//   - page: the page, whose token and version are filled in here.
//
// Returns:
//   - error: a failure to draw the page.
func drawCode(c fiber.Ctx, status int, page *layout.CodePage) error {
	page.CSRFToken = csrf.TokenFromContext(c)
	page.Version = version.Version

	setNoStore(c, status)

	err := layout.Code(page).Render(c.Context(), c.Response().BodyWriter())
	if err != nil {
		return fmt.Errorf("render code: %w", err)
	}

	return nil
}

// forgetPending ends the wait of the session's sign-in.
//
// Parameters:
//   - sessions: the request's session.
func forgetPending(sessions *session.Middleware) {
	for _, key := range pendingKeys {
		sessions.Delete(key)
	}
}

// toSignIn sends a request without a sign-in waiting to the sign-in page.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failure to redirect.
func toSignIn(c fiber.Ctx) error {
	return c.Redirect().Status(fiber.StatusSeeOther).To("/auth/login")
}
