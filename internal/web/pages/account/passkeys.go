// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/session"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/factors"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/credentials"
	accountUI "github.com/nicholas-fedor/gpsu/internal/web/ui/account"
)

// keyPasskeyRegister is the session key of a passkey registration that
// waits for the browser's answer.
const keyPasskeyRegister = "passkey.register"

// addPasskey adds the passkey the browser made. The account's first second
// factor shows its recovery codes once.
//
// Parameters:
//   - c: the request, with the name, the current password, and the
//     browser's answer.
//
// Returns:
//   - error: a failed statement, or a failure to draw the page.
func (s *Page) addPasskey(c fiber.Ctx) error {
	sessions := session.FromContext(c)

	kept, found := sessions.Get(keyPasskeyRegister).(string)
	if !found {
		kept = ""
	}

	sessions.Delete(keyPasskeyRegister)

	name := c.FormValue("name")

	codes, err := s.deps.Accounts.AddPasskey(c.Context(), subjectOf(c), secret.Secret(c.FormValue("current")),
		name, []byte(kept), []byte(c.FormValue("response")))
	if err == nil && len(codes) == 0 {
		return changed(c, "passkey-added")
	}

	failed := dialogOf(accountUI.DialogAddPasskey)

	failed.Passkey = &accountUI.PasskeyRow{ID: "", Name: name, Added: "", LastUsed: ""}

	return s.drawCodes(c, failed, codes, err)
}

// beginPasskey starts registering a passkey. The session keeps the
// ceremony. The browser gets its options as JSON.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 when gpsu cannot offer passkeys, or a failed query or
//     statement.
func (s *Page) beginPasskey(c fiber.Ctx) error {
	subject := subjectOf(c)

	ceremony, err := s.deps.Factors.BeginPasskey(c.Context(), subject, accounts.Username(subject))
	if errors.Is(err, factors.ErrNoPasskeys) {
		return fiber.ErrNotFound
	}

	if err != nil {
		return fmt.Errorf("begin a passkey: %w", err)
	}

	session.FromContext(c).Set(keyPasskeyRegister, string(ceremony.Session))

	c.Set(fiber.HeaderCacheControl, "no-store")
	c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)

	return c.Send(ceremony.Options)
}

// passkeyDialog completes a passkey's dialog. A dialog for a passkey the
// account lacks is dropped. A rename keeps the name a refused form sent.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the caller.
//   - card: the caller's second factors.
//   - dialog: the dialog asked for.
//
// Returns:
//   - *accountUI.FactorDialog: the dialog, or nil.
//   - error: a failed query.
func (s *Page) passkeyDialog(
	ctx context.Context, subject string, card *accountUI.SecondFactor, dialog *accountUI.FactorDialog,
) (*accountUI.FactorDialog, error) {
	if dialog.Kind == accountUI.DialogAddPasskey {
		if !card.PasskeysAvailable {
			return nil, nil //nolint:nilnil // No passkeys without a host name.
		}

		return dialog, nil
	}

	if dialog.Passkey == nil {
		return nil, nil //nolint:nilnil // The dialog names no passkey.
	}

	found := rowOf(card, dialog.Passkey.ID)
	if found == nil {
		return nil, nil //nolint:nilnil // The account lacks the passkey.
	}

	if dialog.Passkey.Name == "" || dialog.Kind == accountUI.DialogRemovePasskey {
		dialog.Passkey = found
	}

	if dialog.Kind != accountUI.DialogRemovePasskey {
		return dialog, nil
	}

	dialog.KeepsCodes = card.App || len(card.Passkeys) > 1

	return s.withRequired(ctx, subject, dialog)
}

// removePasskey removes one of the caller's passkeys after a code.
//
// Parameters:
//   - c: the request, with a code from the app or a recovery code.
//
// Returns:
//   - error: a 404 for a passkey the caller lacks, a failed statement, or a
//     failure to draw the page.
func (s *Page) removePasskey(c fiber.Ctx) error {
	id, err := passkeyID(c)
	if err != nil {
		return err
	}

	err = s.deps.Accounts.RemovePasskey(c.Context(), subjectOf(c), id, c.FormValue("code"))

	failed := dialogOf(accountUI.DialogRemovePasskey)

	failed.Passkey = &accountUI.PasskeyRow{ID: c.Params("id"), Name: "", Added: "", LastUsed: ""}

	refused, drawErr := s.redraw(c, failed, err)
	if refused {
		return drawErr
	}

	if errors.Is(err, store.ErrNotFound) {
		return fiber.ErrNotFound
	}

	if err != nil {
		return fmt.Errorf("remove a passkey: %w", err)
	}

	return changed(c, "passkey-removed")
}

// renamePasskey renames one of the caller's passkeys.
//
// Parameters:
//   - c: the request, with the new name.
//
// Returns:
//   - error: a 404 for a passkey the caller lacks, a failed statement, or a
//     failure to draw the page.
func (s *Page) renamePasskey(c fiber.Ctx) error {
	id, err := passkeyID(c)
	if err != nil {
		return err
	}

	name := c.FormValue("name")

	err = s.deps.Factors.RenamePasskey(c.Context(), subjectOf(c), id, name)

	failed := dialogOf(accountUI.DialogRenamePasskey)

	failed.Passkey = &accountUI.PasskeyRow{ID: c.Params("id"), Name: name, Added: "", LastUsed: ""}

	refused, drawErr := s.redraw(c, failed, err)
	if refused {
		return drawErr
	}

	if errors.Is(err, store.ErrNotFound) {
		return fiber.ErrNotFound
	}

	if err != nil {
		return fmt.Errorf("rename a passkey: %w", err)
	}

	return changed(c, "passkey-renamed")
}

// passkeyID reads the passkey a path names.
//
// Parameters:
//   - c: the request, whose :id is a credential ID in unpadded base64url.
//
// Returns:
//   - []byte: the credential ID.
//   - error: a 404 for an ID that does not decode.
func passkeyID(c fiber.Ctx) ([]byte, error) {
	id, err := base64.RawURLEncoding.DecodeString(c.Params("id"))
	if err != nil || len(id) == 0 {
		return nil, fiber.ErrNotFound
	}

	return id, nil
}

// rowOf finds one of the card's passkeys.
//
// Parameters:
//   - card: the caller's second factors.
//   - id: the passkey's ID as its links name it.
//
// Returns:
//   - *accountUI.PasskeyRow: the passkey, or nil when the card lacks it.
func rowOf(card *accountUI.SecondFactor, id string) *accountUI.PasskeyRow {
	for i := range card.Passkeys {
		if card.Passkeys[i].ID == id {
			return &card.Passkeys[i]
		}
	}

	return nil
}

// passkeyRows lists passkeys as the Passkeys card shows them.
//
// Parameters:
//   - passkeys: the passkeys.
//   - preferences: how the caller reads times.
//
// Returns:
//   - []accountUI.PasskeyRow: the rows.
func passkeyRows(passkeys []factors.Passkey, preferences *users.Preferences) []accountUI.PasskeyRow {
	rows := make([]accountUI.PasskeyRow, 0, len(passkeys))

	for i := range passkeys {
		row := accountUI.PasskeyRow{
			ID: base64.RawURLEncoding.EncodeToString(passkeys[i].ID), Name: passkeys[i].Name,
			Added: credentials.Stamp(passkeys[i].Added, preferences), LastUsed: "",
		}

		if !passkeys[i].LastUsed.IsZero() {
			row.LastUsed = credentials.Stamp(passkeys[i].LastUsed, preferences)
		}

		rows = append(rows, row)
	}

	return rows
}
