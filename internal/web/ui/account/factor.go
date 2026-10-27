// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import "github.com/nicholas-fedor/gpsu/internal/web/ui"

// SecondFactor is the cards of a local account's second factors.
type SecondFactor struct {
	// Passkeys are the account's passkeys, oldest first.
	Passkeys []PasskeyRow

	// Summary is the account's app and recovery codes.
	Summary ui.SecondFactor

	// Available reports that the account can add a second factor. That
	// needs gpsu's seal key.
	Available bool

	// PasskeysAvailable reports that the account can add a passkey. That
	// also needs a public URL whose host is a name.
	PasskeysAvailable bool
}

// PasskeyRow is one passkey as the Passkeys card lists it.
type PasskeyRow struct {
	// ID is the credential ID in unpadded base64url. Its links name it.
	ID string

	// Name is what the user calls it.
	Name string

	// Added says when it was added, such as "10-21 08:40".
	Added string

	// LastUsed says when it last signed in, or is "" when it never has.
	LastUsed string
}

// FactorDialog is a dialog over the page that changes the second factor.
type FactorDialog struct {
	// Passkey is the passkey a rename or a removal concerns, or nil.
	Passkey *PasskeyRow

	// Kind names the dialog, such as [DialogAddApp].
	Kind string

	// URI is the key URI the add dialog's QR code holds.
	URI string

	// Key is the new app's key for typing into the app.
	Key string

	// Error explains a refused form, or is "".
	Error string

	// Codes are new recovery codes. Only now does gpsu show them.
	Codes []string

	// Required reports an account that must have a second factor. Removing
	// its last one means adding one at the next sign-in.
	Required bool

	// KeepsCodes reports a removal that leaves another second factor. The
	// recovery codes then keep working.
	KeepsCodes bool
}

// Dialogs of the second factor.
const (
	// DialogAddApp adds an authenticator app.
	DialogAddApp = "add-app"

	// DialogCodes shows new recovery codes once.
	DialogCodes = "codes"

	// DialogNewCodes asks for a code before it makes new recovery codes.
	DialogNewCodes = "new-codes"

	// DialogRemoveApp asks for a code before it removes the app.
	DialogRemoveApp = "remove-app"

	// DialogAddPasskey adds a passkey.
	DialogAddPasskey = "add-passkey"

	// DialogRenamePasskey renames a passkey.
	DialogRenamePasskey = "rename-passkey"

	// DialogRemovePasskey asks for a code before it removes a passkey.
	DialogRemovePasskey = "remove-passkey"
)

// typedName returns the passkey name a refused form sent, or "".
//
// Parameters:
//   - dialog: the dialog.
//
// Returns:
//   - string: the name.
func typedName(dialog FactorDialog) string {
	if dialog.Passkey == nil {
		return ""
	}

	return dialog.Passkey.Name
}
