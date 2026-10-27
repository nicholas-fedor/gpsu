// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import "github.com/nicholas-fedor/gpsu/internal/web/ui"

// User is a user's page.
type User struct {
	// Confirm asks to confirm disabling the user, or is nil.
	Confirm *Confirm

	// Link is a new setup link, shown once, or nil.
	Link *SetupLink

	// SecondFactor is a local account's app and recovery codes, or nil for
	// a user without a local password.
	SecondFactor *ui.SecondFactor

	// ConfirmRemoveFactors asks to confirm removing the user's second
	// factors, or is nil. Its effect follows from [User.RequiresSecondFactor].
	ConfirmRemoveFactors *Confirm

	// Kind says where the user's sign-in comes from: [KindProvider],
	// [KindNone], [KindPending], or [KindPassword].
	Kind string

	// Account names the user's local account, such as "Local account
	// riley", or is "" for a user of the identity provider.
	Account string

	// Base is the path of the user's page. Its forms post under it.
	Base string

	// Name is the user's name.
	Name string

	// Email is their email address, or "".
	Email string

	// Subject is their subject at the identity provider.
	Subject string

	// Role names their role, or "No role". An example is "Operator".
	Role string

	// Status says whether they may sign in. An example is "Active".
	Status string

	// GroupRole names the role their groups give, or "No role".
	GroupRole string

	// Override is the role set in gpsu, or "" when their groups decide.
	Override string

	// FirstSeen says when they first signed in.
	FirstSeen string

	// LastSeen says when they were last seen.
	LastSeen string

	// TokenAccess says what their tokens may do.
	TokenAccess string

	// Notice confirms a change, or is "".
	Notice string

	// Error explains a change that failed, or is "".
	Error string

	// CSRFToken is the session's token. Every form sends it.
	CSRFToken string

	// RoleTone is how the role's badge reads.
	RoleTone ui.Tone

	// StatusTone is how the status reads.
	StatusTone ui.Tone

	// Logins are their active logins.
	Logins []ui.Login

	// Tokens are their API tokens.
	Tokens []ui.Token

	// Disabled reports a user who may not sign in.
	Disabled bool

	// Owner reports the user who owns gpsu.
	Owner bool

	// Self reports the admin's own page.
	Self bool

	// Protected reports the owner's page seen by another admin. Only the
	// owner can change the owner's account.
	Protected bool

	// CanTransfer reports that the owner may hand ownership to this user.
	CanTransfer bool

	// RequiresSecondFactor reports an account that must have a second factor.
	RequiresSecondFactor bool
}

// Confirm says what a change to a user does before it is done.
type Confirm struct {
	// Effect says what changes at once.
	Effect string

	// Actor names the admin as the audit log records them.
	Actor string
}

// Kinds of sign-in, as [User.Kind] holds them.
const (
	// KindProvider signs in through the identity provider.
	KindProvider = "provider"

	// KindNone is a local user without an account. It cannot sign in.
	KindNone = "none"

	// KindPending is a local account that waits for its password.
	KindPending = "pending"

	// KindPassword is a local account with a password.
	KindPassword = "password"
)
