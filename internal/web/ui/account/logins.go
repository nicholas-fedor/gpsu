// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

// Login is one of the user's active logins.
type Login struct {
	// ID identifies it.
	ID string

	// Kind names how it signed in, such as "Browser" or "CLI".
	Kind string

	// Client names what signed in, such as "Firefox on Linux".
	Client string

	// Address is where it signed in from.
	Address string

	// Started is when it signed in.
	Started string

	// LastActive is when it was last used.
	LastActive string

	// Current marks the login of this browser.
	Current bool
}
