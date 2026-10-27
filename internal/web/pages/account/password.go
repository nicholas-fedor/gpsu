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
)

// Accounts changes local accounts' passwords and second factors.
// [accounts.Service] implements it.
type Accounts interface {
	// AddApp adds the authenticator app that waits on a user's own account.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//   - current: the current password.
	//   - code: a code from the new app.
	//
	// Returns:
	//   - []secret.Secret: the account's new recovery codes.
	//   - error: [accounts.ErrCurrent], an [*accounts.ThrottledError],
	//     [factors.ErrCode], [factors.ErrNotPending], or a failed query or
	//     statement.
	AddApp(ctx context.Context, subject string, current secret.Secret, code string) ([]secret.Secret, error)

	// AddPasskey adds the passkey a registration made to a user's own
	// account.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//   - current: the current password.
	//   - name: what the user calls the passkey.
	//   - session: the ceremony's session.
	//   - response: the browser's registration response, as JSON.
	//
	// Returns:
	//   - []secret.Secret: new recovery codes, or nil.
	//   - error: [accounts.ErrCurrent], an [*accounts.ThrottledError],
	//     [factors.ErrPasskeyName], [factors.ErrPasskey], or a failed query or
	//     statement.
	AddPasskey(
		ctx context.Context, subject string, current secret.Secret, name string, session, response []byte,
	) ([]secret.Secret, error)

	// NewRecoveryCodes replaces a user's own recovery codes after a code.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//   - code: a code from the app or a recovery code.
	//
	// Returns:
	//   - []secret.Secret: the new codes.
	//   - error: [factors.ErrCode], an [*accounts.ThrottledError], or a
	//     failed query or statement.
	NewRecoveryCodes(ctx context.Context, subject, code string) ([]secret.Secret, error)

	// RemoveApp removes a user's own authenticator app after a code.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//   - code: a code from the app or a recovery code.
	//
	// Returns:
	//   - error: [factors.ErrCode], an [*accounts.ThrottledError], or a
	//     failed statement.
	RemoveApp(ctx context.Context, subject, code string) error

	// RemovePasskey removes one of a user's own passkeys after a code.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//   - id: the passkey's credential ID.
	//   - code: a code from the app or a recovery code.
	//
	// Returns:
	//   - error: [factors.ErrCode], an [*accounts.ThrottledError], a not
	//     found error for a passkey the user lacks, or a failed statement.
	RemovePasskey(ctx context.Context, subject string, id []byte, code string) error

	// RequiresSecondFactor reports whether an account must have a second
	// factor.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//
	// Returns:
	//   - bool: true when it must.
	//   - error: a failed query.
	RequiresSecondFactor(ctx context.Context, subject string) (bool, error)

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
				form: nil, created: nil, dialog: nil, notice: "", err: refusal.message,
			})
		}
	}

	if err != nil {
		return fmt.Errorf("change password: %w", err)
	}

	s.deps.Live.Disconnect(caller.User.Subject)

	return c.Redirect().Status(fiber.StatusSeeOther).To("/account?done=password")
}

// changesPassword reports whether the caller may change their own password.
// Only a local account with a password may.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the caller.
//
// Returns:
//   - bool: true for a local account with a password.
//   - error: a failed query.
func (s *Page) changesPassword(ctx context.Context, subject string) (bool, error) {
	if s.deps.Accounts == nil {
		return false, nil
	}

	kind, err := s.deps.Accounts.Kind(ctx, subject)
	if err != nil {
		return false, fmt.Errorf("read the account: %w", err)
	}

	return kind == accounts.KindPassword, nil
}
