// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

// SecondFactor is the card of a local account's second factor.
type SecondFactor struct {
	// Added says when the app was added, such as "10-21 08:40".
	Added string

	// LastUsed says when a code from the app was last used, or "never".
	LastUsed string

	// RecoveryCodes counts the unused recovery codes, such as "8".
	RecoveryCodes string

	// App reports an authenticator app.
	App bool

	// Available reports that the account can add an app. That needs gpsu's
	// seal key.
	Available bool
}

// FactorDialog is a dialog over the page that changes the second factor.
type FactorDialog struct {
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

	// Required reports an account that must have an app. Removing it then
	// means adding one at the next sign-in.
	Required bool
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
)
