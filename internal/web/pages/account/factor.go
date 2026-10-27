// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/factors"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/credentials"
	accountUI "github.com/nicholas-fedor/gpsu/internal/web/ui/account"
)

// Factors reads a local account's second factors. It also makes the key of
// an app to add. [factors.Service] implements it.
type Factors interface {
	// Available reports whether accounts can add an authenticator app.
	//
	// Returns:
	//   - bool: true with a seal key.
	Available() bool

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

	// BeginPasskey starts registering a passkey.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - account: names the account in the authenticator.
	//
	// Returns:
	//   - factors.Ceremony: the options and the session.
	//   - error: [factors.ErrNoPasskeys], or a failed query or statement.
	BeginPasskey(ctx context.Context, subject, account string) (factors.Ceremony, error)

	// Passkeys returns an account's passkeys.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//
	// Returns:
	//   - []factors.Passkey: the passkeys, oldest first.
	//   - error: a failed query.
	Passkeys(ctx context.Context, subject string) ([]factors.Passkey, error)

	// PasskeysAvailable reports whether gpsu can offer passkeys.
	//
	// Returns:
	//   - bool: true with a seal key and a public URL whose host is a name.
	PasskeysAvailable() bool

	// RenamePasskey renames one of an account's passkeys.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - id: the credential ID.
	//   - name: the new name.
	//
	// Returns:
	//   - error: [factors.ErrPasskeyName], a not found error for a passkey
	//     the account lacks, or a failed statement.
	RenamePasskey(ctx context.Context, subject string, id []byte, name string) error

	// Status returns what second factors an account has.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//
	// Returns:
	//   - factors.Status: the factors.
	//   - error: a failed query.
	Status(ctx context.Context, subject string) (factors.Status, error)
}

// codeRefusals explain each refused form of the second factor.
var codeRefusals = []struct {
	// err is the refusal.
	err error

	// message explains it.
	message string
}{
	{err: accounts.ErrCurrent, message: "Current password is incorrect."},
	{err: factors.ErrCode, message: "That code is wrong or was already used. Enter the newest code from your app."},
	{err: accounts.ErrThrottled, message: "Too many wrong attempts. Wait a few minutes before you try again."},
	{err: factors.ErrNotPending, message: "That key expired. Scan this new code and try again."},
	{err: factors.ErrNoKey, message: "gpsu can't check codes without its seal key. Restore the key and try again."},
	{err: factors.ErrPasskeyName, message: "Enter a name of 1 to 64 characters."},
	{err: factors.ErrPasskey, message: "Your device didn't make a passkey. Try again, or use another device."},
}

// addApp adds the authenticator app the dialog showed. It shows the new
// recovery codes once.
//
// Parameters:
//   - c: the request, with the current password and the app's first code.
//
// Returns:
//   - error: a failed statement, or a failure to draw the page.
func (s *Page) addApp(c fiber.Ctx) error {
	codes, err := s.deps.Accounts.AddApp(c.Context(), subjectOf(c), secret.Secret(c.FormValue("current")),
		c.FormValue("code"))

	return s.drawCodes(c, dialogOf(accountUI.DialogAddApp), codes, err)
}

// newCodes replaces the caller's recovery codes after a code. It shows the
// new ones once.
//
// Parameters:
//   - c: the request, with a code from the app or a recovery code.
//
// Returns:
//   - error: a failed statement, or a failure to draw the page.
func (s *Page) newCodes(c fiber.Ctx) error {
	codes, err := s.deps.Accounts.NewRecoveryCodes(c.Context(), subjectOf(c), c.FormValue("code"))

	return s.drawCodes(c, dialogOf(accountUI.DialogNewCodes), codes, err)
}

// removeApp removes the caller's authenticator app and recovery codes after
// a code.
//
// Parameters:
//   - c: the request, with a code from the app or a recovery code.
//
// Returns:
//   - error: a failed statement, or a failure to draw the page.
func (s *Page) removeApp(c fiber.Ctx) error {
	err := s.deps.Accounts.RemoveApp(c.Context(), subjectOf(c), c.FormValue("code"))

	refused, drawErr := s.redraw(c, dialogOf(accountUI.DialogRemoveApp), err)
	if refused {
		return drawErr
	}

	if err != nil {
		return fmt.Errorf("remove the authenticator app: %w", err)
	}

	return changed(c, "app-removed")
}

// drawCodes draws the page after a form that makes recovery codes. New codes
// show in a dialog. A refusal draws the form's dialog again with the reason.
//
// Parameters:
//   - c: the request.
//   - failed: the form's dialog, drawn again after a refusal.
//   - codes: the new codes.
//   - err: the form's failure, or nil.
//
// Returns:
//   - error: a failed statement, or a failure to draw the page.
func (s *Page) drawCodes(c fiber.Ctx, failed *accountUI.FactorDialog, codes []secret.Secret, err error) error {
	refused, drawErr := s.redraw(c, failed, err)
	if refused {
		return drawErr
	}

	if err != nil {
		return fmt.Errorf("make recovery codes: %w", err)
	}

	shown := make([]string, 0, len(codes))
	for _, code := range codes {
		shown = append(shown, code.Reveal())
	}

	c.Set(fiber.HeaderCacheControl, "no-store")

	codesDialog := dialogOf(accountUI.DialogCodes)

	codesDialog.Codes = shown

	return s.draw(c, fiber.StatusOK, &outcome{form: nil, created: nil, dialog: codesDialog, notice: "", err: ""})
}

// openDialog completes the dialog the page asked for. A dialog the account
// cannot use is dropped. New codes come only from a form, so their dialog
// always opens.
//
// Parameters:
//   - c: the request.
//   - subject: the caller.
//   - card: the caller's second factor.
//   - dialog: the dialog asked for, or nil.
//
// Returns:
//   - *accountUI.FactorDialog: the dialog, or nil.
//   - error: a failed query or statement.
func (s *Page) openDialog(
	c fiber.Ctx, subject string, card *accountUI.SecondFactor, dialog *accountUI.FactorDialog,
) (*accountUI.FactorDialog, error) {
	if dialog == nil {
		return nil, nil //nolint:nilnil // No dialog is not an error.
	}

	var err error

	switch dialog.Kind {
	case accountUI.DialogCodes:
	case accountUI.DialogNewCodes:
		if !card.Summary.Enabled {
			return nil, nil //nolint:nilnil // New codes need an app or a passkey.
		}
	case accountUI.DialogAddApp, accountUI.DialogRemoveApp:
		dialog, err = s.appDialog(c.Context(), subject, card, dialog)
	case accountUI.DialogAddPasskey, accountUI.DialogRenamePasskey, accountUI.DialogRemovePasskey:
		dialog, err = s.passkeyDialog(c.Context(), subject, card, dialog)
	default:
		return nil, nil //nolint:nilnil // An unknown dialog opens nothing.
	}

	if err != nil {
		return nil, fmt.Errorf("open the second factor's dialog: %w", err)
	}

	return dialog, nil
}

// secondFactor builds the card of the caller's second factor. Only a local
// account with a password has one.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the caller.
//   - preferences: how the caller reads times.
//
// Returns:
//   - *accountUI.SecondFactor: the card, or nil for none.
//   - error: a failed query.
func (s *Page) secondFactor(
	ctx context.Context, subject string, preferences *users.Preferences,
) (*accountUI.SecondFactor, error) {
	if s.deps.Factors == nil {
		return nil, nil //nolint:nilnil // No card is not an error.
	}

	local, err := s.changesPassword(ctx, subject)
	if err != nil || !local {
		return nil, err
	}

	status, err := s.deps.Factors.Status(ctx, subject)
	if err != nil {
		return nil, fmt.Errorf("read the second factor: %w", err)
	}

	passkeys, err := s.deps.Factors.Passkeys(ctx, subject)
	if err != nil {
		return nil, fmt.Errorf("read the passkeys: %w", err)
	}

	return &accountUI.SecondFactor{
		Summary: credentials.SecondFactor(&status, preferences), Passkeys: passkeyRows(passkeys, preferences),
		Available: s.deps.Factors.Available(), PasskeysAvailable: s.deps.Factors.PasskeysAvailable(),
	}, nil
}

// appDialog completes the app's dialog. Adding one shows its key. Removing
// it says what else the account keeps.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the caller.
//   - card: the caller's second factors.
//   - dialog: the dialog asked for.
//
// Returns:
//   - *accountUI.FactorDialog: the dialog, or nil.
//   - error: a failed query or statement.
func (s *Page) appDialog(
	ctx context.Context, subject string, card *accountUI.SecondFactor, dialog *accountUI.FactorDialog,
) (*accountUI.FactorDialog, error) {
	if dialog.Kind == accountUI.DialogAddApp {
		return s.withKey(ctx, subject, dialog, card)
	}

	if !card.Summary.App {
		return nil, nil //nolint:nilnil // There is no app to remove.
	}

	dialog.KeepsCodes = len(card.Passkeys) > 0

	return s.withRequired(ctx, subject, dialog)
}

// redraw draws a form's dialog again after a refusal, with the reason.
//
// Parameters:
//   - c: the request.
//   - failed: the form's dialog.
//   - err: the form's failure, or nil.
//
// Returns:
//   - bool: true when err was a refusal the dialog explains.
//   - error: a failure to draw the page.
func (s *Page) redraw(c fiber.Ctx, failed *accountUI.FactorDialog, err error) (bool, error) {
	message := refusalOf(err)
	if message == "" {
		return false, nil
	}

	failed.Error = message

	return true, s.draw(c, fiber.StatusBadRequest, &outcome{
		form: nil, created: nil, dialog: failed, notice: "", err: "",
	})
}

// withRequired says in a removal's dialog whether the account must have a
// second factor.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the caller.
//   - dialog: the removal's dialog.
//
// Returns:
//   - *accountUI.FactorDialog: the dialog.
//   - error: a failed query.
func (s *Page) withRequired(
	ctx context.Context, subject string, dialog *accountUI.FactorDialog,
) (*accountUI.FactorDialog, error) {
	required, err := s.deps.Accounts.RequiresSecondFactor(ctx, subject)
	if err != nil {
		return nil, err //nolint:wrapcheck // The caller wraps it.
	}

	dialog.Required = required

	return dialog, nil
}

// withKey adds the key of the app to add to its dialog. An account with an
// app or without a seal key gets no dialog.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the caller.
//   - dialog: the add dialog.
//   - card: the caller's second factor.
//
// Returns:
//   - *accountUI.FactorDialog: the dialog, or nil.
//   - error: a failed statement.
func (s *Page) withKey(
	ctx context.Context, subject string, dialog *accountUI.FactorDialog, card *accountUI.SecondFactor,
) (*accountUI.FactorDialog, error) {
	if card.Summary.App || !card.Available {
		return nil, nil //nolint:nilnil // No dialog is not an error.
	}

	enrollment, err := s.deps.Factors.Begin(ctx, subject, accounts.Username(subject))
	if errors.Is(err, factors.ErrEnrolled) {
		return nil, nil //nolint:nilnil // An app added from another tab leaves no dialog.
	}

	if err != nil {
		return nil, err //nolint:wrapcheck // The caller wraps it.
	}

	dialog.URI, dialog.Key = enrollment.URI.Reveal(), enrollment.Secret.Reveal()

	return dialog, nil
}

// refusalOf explains a refused form of the second factor.
//
// Parameters:
//   - err: the form's failure, or nil.
//
// Returns:
//   - string: the explanation, or "" for no refusal.
func refusalOf(err error) string {
	for _, refusal := range codeRefusals {
		if errors.Is(err, refusal.err) {
			return refusal.message
		}
	}

	return ""
}

// dialogOf returns a dialog of the second factor.
//
// Parameters:
//   - kind: the dialog, such as [accountUI.DialogRemoveApp].
//
// Returns:
//   - *accountUI.FactorDialog: the dialog.
func dialogOf(kind string) *accountUI.FactorDialog {
	return &accountUI.FactorDialog{
		Kind: kind, URI: "", Key: "", Error: "", Codes: nil, Passkey: nil, Required: false, KeepsCodes: false,
	}
}
