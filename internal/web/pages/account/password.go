// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	accountUI "github.com/nicholas-fedor/gpsu/internal/web/ui/account"
)

// Accounts changes the passwords of local accounts.
// [accounts.Service] implements it.
type Accounts interface {
	// Kind says where a user's sign-in comes from.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//
	// Returns:
	//   - accounts.Kind: where it comes from.
	//   - error: a failed query.
	Kind(ctx context.Context, subject string) (accounts.Kind, error)

	// ChangePassword changes a user's own password. Their other logins end.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//   - loginID: the login making the change.
	//   - change: the current and new passwords.
	//
	// Returns:
	//   - error: [accounts.ErrNotManaged], [accounts.ErrMismatch],
	//     [accounts.ErrCurrent], an [*accounts.ThrottledError], an error from
	//     [password.Check], or a failed statement.
	ChangePassword(ctx context.Context, subject, loginID string, change *accounts.Password) error
}

// passwordRefusals explain each password change the service refuses.
var passwordRefusals = []struct {
	// err is the refusal.
	err error

	// message explains it.
	message string
}{
	{err: accounts.ErrCurrent, message: "Current password is incorrect."},
	{err: accounts.ErrMismatch, message: "New passwords don't match."},
	{err: accounts.ErrThrottled, message: "Too many wrong passwords. Wait a few minutes before you try again."},
	{err: accounts.ErrNotManaged, message: "Your password is not set here."},
	{err: password.ErrTooShort, message: "Use at least " + strconv.Itoa(password.MinLength) + " characters."},
	{err: password.ErrTooLong, message: "Use at most " + strconv.Itoa(password.MaxLength) + " characters."},
}

// changePassword changes the caller's own password. Their other logins and
// live streams end. This login stays signed in.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to draw the page.
func (s *Page) changePassword(c fiber.Ctx) error {
	caller := authz.CallerOf(c)

	err := s.deps.Accounts.ChangePassword(c.Context(), caller.User.Subject, caller.LoginID, &accounts.Password{
		Current: secret.Secret(c.FormValue("current")), New: secret.Secret(c.FormValue("password")),
		Confirm: secret.Secret(c.FormValue("confirm")),
	})

	for _, refusal := range passwordRefusals {
		if errors.Is(err, refusal.err) {
			return s.draw(c, fiber.StatusBadRequest, &outcome{
				form: nil, created: nil, notice: "", err: refusal.message,
			})
		}
	}

	if err != nil {
		return fmt.Errorf("change password: %w", err)
	}

	s.deps.Live.Disconnect(caller.User.Subject)

	return c.Redirect().Status(fiber.StatusSeeOther).To("/account?done=password")
}

// passwordCard returns the caller's password card.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the caller.
//
// Returns:
//   - *accountUI.Password: the card, or nil for a user of the identity
//     provider.
//   - error: a failed query.
func (s *Page) passwordCard(ctx context.Context, subject string) (*accountUI.Password, error) {
	if s.deps.Accounts == nil {
		return nil, nil //nolint:nilnil // Without local accounts there is no card, and that is not a failure.
	}

	kind, err := s.deps.Accounts.Kind(ctx, subject)
	if err != nil {
		return nil, fmt.Errorf("read the account: %w", err)
	}

	switch kind {
	case accounts.KindConfig:
		return &accountUI.Password{Configured: true}, nil
	case accounts.KindPassword:
		return &accountUI.Password{Configured: false}, nil
	default:
		return nil, nil //nolint:nilnil // Only a local account has a card, and that is not a failure.
	}
}
