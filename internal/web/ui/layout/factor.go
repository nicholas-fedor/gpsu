// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package layout

// CodePage asks for the second factor that finishes a sign-in.
type CodePage struct {
	// Username names the account signing in.
	Username string

	// Error explains a refused code, or is "".
	Error string

	// Wait says how long a throttled username waits, such as "30 seconds",
	// or is "".
	Wait string

	// CSRFToken is the session's token, sent with the form.
	CSRFToken string

	// Version is gpsu's version.
	Version string

	// App reports an account with an authenticator app.
	App bool

	// Passkey reports an account with a passkey.
	Passkey bool
}

// AddAppPage adds a second factor before a sign-in finishes: an
// authenticator app, or a passkey when gpsu can offer passkeys.
type AddAppPage struct {
	// URI is the key URI the QR code holds.
	URI string

	// Key is the app's key in base32 for typing into the app.
	Key string

	// Error explains a refused code, or is "".
	Error string

	// CSRFToken is the session's token, sent with the form.
	CSRFToken string

	// Version is gpsu's version.
	Version string

	// Passkeys reports that a passkey can be the second factor instead.
	Passkeys bool
}

// SaveCodesPage shows an account's new recovery codes once.
type SaveCodesPage struct {
	// CSRFToken is the session's token, sent with the form.
	CSRFToken string

	// Version is gpsu's version.
	Version string
	// Codes are the recovery codes.
	Codes []string
}

// Title names the page. It offers a second factor of either kind when gpsu
// can offer passkeys.
//
// Returns:
//   - string: the title.
func (p *AddAppPage) Title() string {
	if p.Passkeys {
		return "Add a second factor"
	}

	return "Set up an authenticator app"
}
