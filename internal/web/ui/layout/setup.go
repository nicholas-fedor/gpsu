// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package layout

// SetupPage is the page a setup link opens. The user sets the password of
// their local account there.
type SetupPage struct {
	// Action is where the form posts: the link's own path.
	Action string

	// Username names the account.
	Username string

	// Expires says when the link stops working.
	Expires string

	// Error explains a password the form refused, or is "".
	Error string

	// CSRFToken is the session's token, sent with the form.
	CSRFToken string

	// Version is gpsu's version.
	Version string
}

// OwnerSetupPage is the page that sets up gpsu's owner with the setup code.
type OwnerSetupPage struct {
	// Error explains a setup the form refused, or is "".
	Error string

	// Username is the username typed before, or "".
	Username string

	// CSRFToken is the session's token, sent with the form.
	CSRFToken string

	// Version is gpsu's version.
	Version string
}
