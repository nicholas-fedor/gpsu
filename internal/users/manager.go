// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Gate decides whether a request's user may use gpsu. [Service] implements
// it.
type Gate interface {
	// Browser decides a request that carries a browser session.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - loginID: the session's login.
	//
	// Returns:
	//   - Caller: the request's user.
	//   - error: [ErrSignedOut], [ErrNoAccess], or a failed query.
	Browser(ctx context.Context, loginID string) (Caller, error)

	// CLI decides a request that carries a command-line client's token.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - identity: the verified token's identity.
	//   - client: the client's User-Agent and address.
	//
	// Returns:
	//   - Caller: the request's user.
	//   - error: [ErrNotRegistered], [ErrSignedOut], [ErrNoAccess], or a
	//     failed query.
	CLI(ctx context.Context, identity *auth.Identity, client Client) (Caller, error)

	// SignIn records a browser sign-in.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - identity: the verified sign-in's identity.
	//   - client: the browser's User-Agent and address.
	//
	// Returns:
	//   - Caller: the user and their new login.
	//   - error: [ErrNoAccess], or a failed statement.
	SignIn(ctx context.Context, identity *auth.Identity, client Client) (Caller, error)

	// Token decides a request that carries a personal API token.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - raw: the token.
	//
	// Returns:
	//   - Caller: the token's owner.
	//   - error: [ErrSignedOut], [ErrNoAccess], or a failed query.
	Token(ctx context.Context, raw string) (Caller, error)
}

// Directory manages users, their logins, and their tokens. [Service]
// implements it.
type Directory interface {
	// Change applies an admin's change to a user.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin's subject.
	//   - subject: the user.
	//   - change: the change.
	//
	// Returns:
	//   - User: the user after the change.
	//   - error: [ErrInvalid], [ErrNotFound], [ErrLastAdmin], or a failed
	//     statement.
	Change(ctx context.Context, actor, subject string, change Change) (User, error)

	// CreateToken creates a personal API token.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the owner.
	//   - name: what the owner calls it.
	//   - lifetime: how long it lasts.
	//
	// Returns:
	//   - Token: the token.
	//   - string: the whole token, shown only now.
	//   - error: [ErrInvalid], or a failed statement.
	CreateToken(ctx context.Context, subject, name string, lifetime time.Duration) (Token, string, error)

	// DeleteToken deletes one of a user's tokens.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who deletes it.
	//   - subject: the owner.
	//   - id: the token.
	//
	// Returns:
	//   - error: [ErrNotFound], or a failed statement.
	DeleteToken(ctx context.Context, actor, subject, id string) error

	// Get returns a user.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//
	// Returns:
	//   - User: the user.
	//   - error: [ErrNotFound], or a failed query.
	Get(ctx context.Context, subject string) (User, error)

	// List returns every user.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - []User: the users.
	//   - error: a failed query.
	List(ctx context.Context) ([]User, error)

	// Logins returns a user's active logins.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//
	// Returns:
	//   - []store.Login: the logins.
	//   - error: a failed query.
	Logins(ctx context.Context, subject string) ([]store.Login, error)

	// RevokeLogin ends one of a user's logins.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who revokes it.
	//   - subject: the login's user.
	//   - id: the login.
	//
	// Returns:
	//   - error: [ErrNotFound], or a failed statement.
	RevokeLogin(ctx context.Context, actor, subject, id string) error

	// SignOutEverywhere ends every login and token of a user.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who signs them out.
	//   - subject: the user.
	//
	// Returns:
	//   - error: [ErrNotFound], or a failed statement.
	SignOutEverywhere(ctx context.Context, actor, subject string) error

	// Tokens returns a user's tokens.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//
	// Returns:
	//   - []Token: the tokens.
	//   - error: a failed query.
	Tokens(ctx context.Context, subject string) ([]Token, error)
}

// Profile keeps each user's own preferences.
type Profile interface {
	// Preferences returns a user's preferences.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//
	// Returns:
	//   - Preferences: the preferences.
	//   - error: a failed query.
	Preferences(ctx context.Context, subject string) (Preferences, error)

	// SavePreferences replaces a user's preferences.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//   - preferences: the preferences.
	//
	// Returns:
	//   - error: [ErrInvalid], or a failed statement.
	SavePreferences(ctx context.Context, subject string, preferences Preferences) error
}

// Ownership says who owns gpsu and hands it over. [Service] implements it.
type Ownership interface {
	// Owner returns the subject of the user who owns gpsu.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - string: the owner's subject, or "" when gpsu has none.
	//   - error: a failed query.
	Owner(ctx context.Context) (string, error)

	// TransferOwner hands ownership of gpsu to another admin.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the owner.
	//   - subject: the new owner.
	//
	// Returns:
	//   - error: [store.ErrNotOwner], [store.ErrOwnerTarget], or a failed statement.
	TransferOwner(ctx context.Context, actor, subject string) error
}

// Manager decides access and manages users. [Service] implements it. The web
// layer takes the interface so that it can be tested with a fake.
type Manager interface {
	Gate
	Directory
	Profile
	Ownership
}

var _ Manager = (*Service)(nil)
