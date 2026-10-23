// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

// Login is one of a user's active logins.
type Login struct {
	// ID identifies it.
	ID string

	// Kind names how it signed in. Examples are "Browser" and "CLI".
	Kind string

	// Client names what signed in. An example is "Firefox on Linux".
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

// Token is one of a user's API tokens.
type Token struct {
	// ID identifies it.
	ID string

	// Name is what the user calls it.
	Name string

	// LastUsed says when it was last used, or "never".
	LastUsed string

	// Expires says when it ends.
	Expires string

	// Soon marks a token that ends within a week.
	Soon bool
}
