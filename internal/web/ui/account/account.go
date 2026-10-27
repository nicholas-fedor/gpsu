// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import "github.com/nicholas-fedor/gpsu/internal/web/ui"

// View is the My account page.
type View struct {
	// Tokens are the user's API tokens, or nil when the role may not create
	// any.
	Tokens *Tokens

	// Created is a token just created, or nil. Its secret shows only once.
	Created *Created

	// SecondFactor is the second factor's card, or nil for an account
	// without a local password.
	SecondFactor *SecondFactor

	// Dialog changes the second factor over the page, or is nil.
	Dialog *FactorDialog

	// Name is the user's name.
	Name string

	// Email is the user's email address, or "".
	Email string

	// Role names the user's role. An example is "Operator".
	Role string

	// RoleFrom says where the role comes from.
	RoleFrom string

	// Notice confirms a change, or is "".
	Notice string

	// Error explains a change that failed, or is "".
	Error string

	// CSRFToken is the session's token. Every form sends it.
	CSRFToken string

	// RoleTone is how the role's badge reads.
	RoleTone ui.Tone

	// Abilities are what the user's role may and may not do.
	Abilities []Ability

	// Logins are the user's active logins from newest to oldest.
	Logins []ui.Login

	// Preferences is the preferences form.
	Preferences Preferences

	// AskAdmin offers users who are not admins a way to ask an admin for more.
	AskAdmin bool

	// ChangesPassword shows the card that changes the user's own password. A
	// local account with a password has it.
	ChangesPassword bool
}

// Ability is one thing a role may or may not do.
type Ability struct {
	// Label says what it is.
	Label string

	// Note says more, or is "". An example is how far back charts go.
	Note string

	// Granted reports that the role may do it.
	Granted bool
}
