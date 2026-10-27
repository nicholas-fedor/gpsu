// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// User is a user and what they may do.
type User struct {
	// Created is when the user first signed in.
	Created time.Time `json:"created"`

	// LastSeen is when the user last signed in or used a token.
	LastSeen time.Time `json:"lastSeen"`

	// Subject is the identity provider's identifier of the user.
	Subject string `json:"subject"`

	// Name is the display name.
	Name string `json:"name"`

	// Email is the email address.
	Email string `json:"email"`

	// Role is what the user may do. It is the role set in gpsu when there is
	// one. Otherwise it is the group role. "" is no access.
	Role auth.Role `json:"role"`

	// GroupRole is the role the user's groups give, or "".
	GroupRole auth.Role `json:"groupRole"`

	// RoleOverride is the role set in gpsu, or "".
	RoleOverride auth.Role `json:"roleOverride"`

	// Disabled reports a user an admin has blocked.
	Disabled bool `json:"disabled"`

	// Owner reports the user who owns gpsu. Only they can change their
	// account.
	Owner bool `json:"owner"`
}

// Caller is a request's user, how they got in, and what they may do.
type Caller struct {
	// Access is what the user's role may do.
	Access access.Policy

	// Via is how the request authenticated.
	Via Via

	// LoginID is the browser or command-line login, or "".
	LoginID string

	// TokenID is the personal API token, or "".
	TokenID string

	// User is the user.
	User User

	// ReadOnly reports a personal API token that may only read.
	ReadOnly bool
}

// Via is how a request authenticated.
type Via string

// Change is an admin's change to a user. A nil field is left as it is.
type Change struct {
	// Role sets the role in gpsu, or "" to use the group role again.
	Role *auth.Role

	// Disabled blocks or unblocks the user.
	Disabled *bool
}

// Service decides access and manages users.
type Service struct {
	// cfg is the configuration.
	cfg Config
}

// How a request authenticated.
const (
	// ViaBrowser is a browser session.
	ViaBrowser Via = "browser"

	// ViaCLI is a command-line client's access token.
	ViaCLI Via = "cli"

	// ViaToken is a personal API token.
	ViaToken Via = "token"
)

// Audit actions.
const (
	actionUserCreated  = "user-created"
	actionUserChanged  = "user-changed"
	actionLoginRevoked = "login-revoked"
	actionSignedOut    = "signed-out-everywhere"
	actionTokenCreated = "token-created"
	actionTokenDeleted = "token-deleted"
	actionOwnerChanged = "owner-transferred"
)

// keyError is the log key of an error.
const keyError = "error"

// Errors.
var (
	// ErrSignedOut reports a login or token that was revoked, expired, or
	// ended by a sign-out everywhere.
	ErrSignedOut = errors.New("users: signed out")

	// ErrNoAccess reports a user who is disabled or has no role.
	ErrNoAccess = errors.New("users: no access")

	// ErrNotRegistered reports a command-line token for a user who has never
	// signed in with a browser.
	ErrNotRegistered = errors.New("users: sign in with a browser first")

	// ErrInvalid reports a change, token, or name that cannot be applied.
	ErrInvalid = errors.New("users: invalid request")

	// ErrNotFound reports a user, login, or token that does not exist.
	ErrNotFound = errors.New("users: not found")

	// ErrOwner reports a change that would leave the owner unable to own
	// gpsu. The owner stays an enabled admin until they hand ownership over.
	ErrOwner = errors.New("users: the owner must stay an enabled admin")

	// ErrOwnerProtected reports a change to the owner's account by someone
	// else.
	ErrOwnerProtected = errors.New("users: only the owner can change the owner's account")

	// ErrOwnerTarget reports a user who may not own gpsu.
	ErrOwnerTarget = errors.New("users: the owner must be an enabled admin with a local password")

	// ErrNotOwner reports a hand-over by someone who does not own gpsu.
	ErrNotOwner = errors.New("users: only the owner can hand over ownership")

	// ErrLastAdmin reports a change that would leave no enabled admin.
	ErrLastAdmin = errors.New("users: the change would leave no enabled admin")
)

// New returns the service.
//
// Parameters:
//   - cfg: the configuration.
//
// Returns:
//   - *Service: the service.
func New(cfg Config) *Service {
	return &Service{cfg: cfg}
}

// Allowed reports a user who may use gpsu.
//
// Returns:
//   - bool: true for an enabled user with a role.
func (u *User) Allowed() bool {
	return !u.Disabled && u.Role.Valid()
}

// Browser decides a request that carries a browser session.
//
// Parameters:
//   - ctx: cancellation.
//   - loginID: the session's login.
//
// Returns:
//   - Caller: the request's user.
//   - error: [ErrSignedOut], [ErrNoAccess], or a failed query.
func (s *Service) Browser(ctx context.Context, loginID string) (Caller, error) {
	login, found, err := s.cfg.Store.Login(ctx, loginID)
	if err != nil {
		return Caller{}, fmt.Errorf("users: %w", err)
	}

	if !found || login.Revoked || login.Kind != store.LoginBrowser || !s.cfg.Now().Before(login.Expires) {
		return Caller{}, ErrSignedOut
	}

	user, err := s.allowed(ctx, login.Subject)
	if err != nil {
		return Caller{}, err
	}

	limits, err := s.cfg.Limits.Limits(ctx)
	if err != nil {
		return Caller{}, fmt.Errorf("users: %w", err)
	}

	now := s.cfg.Now()

	err = s.cfg.Store.TouchLogin(ctx, loginID, now, limits.Expiry(login.Created, now))
	if err != nil {
		return Caller{}, fmt.Errorf("users: %w", err)
	}

	return s.withAccess(ctx, &Caller{
		Access: access.Policy{}, User: user, Via: ViaBrowser, LoginID: loginID, TokenID: "", ReadOnly: false,
	})
}

// CLI decides a request that carries a command-line client's access token.
// The token's user must have signed in with a browser before. When the token
// names its sign-in, that sign-in must not be revoked.
//
// Parameters:
//   - ctx: cancellation.
//   - identity: the verified token's identity.
//   - client: the client's User-Agent and address.
//
// Returns:
//   - Caller: the request's user.
//   - error: [ErrNotRegistered], [ErrSignedOut], [ErrNoAccess], or a failed
//     query.
func (s *Service) CLI(ctx context.Context, identity *auth.Identity, client Client) (Caller, error) {
	stored, found, err := s.cfg.Store.User(ctx, identity.Subject)
	if err != nil {
		return Caller{}, fmt.Errorf("users: %w", err)
	}

	if !found {
		return Caller{}, ErrNotRegistered
	}

	if !issuedAfter(identity.IssuedAt, stored.NotBefore) {
		return Caller{}, ErrSignedOut
	}

	stored, _, err = s.cfg.Store.SeeUser(ctx, sightingOf(identity), s.cfg.Now())
	if err != nil {
		return Caller{}, fmt.Errorf("users: %w", err)
	}

	user := userOf(&stored)
	if !user.Allowed() {
		return Caller{}, ErrNoAccess
	}

	caller := Caller{Access: access.Policy{}, User: user, Via: ViaCLI, LoginID: "", TokenID: "", ReadOnly: false}

	if identity.LoginKey == "" {
		return s.withAccess(ctx, &caller)
	}

	login, err := s.cfg.Store.CLILogin(ctx, &store.Login{
		Created: time.Time{}, LastSeen: time.Time{}, Expires: identity.Expires, ID: newID(),
		Subject: identity.Subject, Kind: store.LoginCLI, Issuer: identity.Issuer, LoginKey: identity.LoginKey,
		UserAgent: client.UserAgent, Address: client.Address, Revoked: false,
	}, s.cfg.Now())
	if err != nil {
		return Caller{}, fmt.Errorf("users: %w", err)
	}

	if login.Revoked {
		return Caller{}, ErrSignedOut
	}

	caller.LoginID = login.ID

	return s.withAccess(ctx, &caller)
}

// Get returns a user.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//
// Returns:
//   - User: the user.
//   - error: [ErrNotFound], or a failed query.
func (s *Service) Get(ctx context.Context, subject string) (User, error) {
	stored, found, err := s.cfg.Store.User(ctx, subject)
	if err != nil {
		return User{}, fmt.Errorf("users: %w", err)
	}

	if !found {
		return User{}, ErrNotFound
	}

	owner, err := s.cfg.Store.Owner(ctx)
	if err != nil {
		return User{}, fmt.Errorf("users: %w", err)
	}

	user := userOf(&stored)

	user.Owner = user.Subject == owner

	return user, nil
}

// List returns every user, by name.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - []User: the users.
//   - error: a failed query.
func (s *Service) List(ctx context.Context) ([]User, error) {
	stored, err := s.cfg.Store.Users(ctx)
	if err != nil {
		return nil, fmt.Errorf("users: %w", err)
	}

	owner, err := s.cfg.Store.Owner(ctx)
	if err != nil {
		return nil, fmt.Errorf("users: %w", err)
	}

	listed := make([]User, 0, len(stored))
	for i := range stored {
		user := userOf(&stored[i])

		user.Owner = user.Subject == owner

		listed = append(listed, user)
	}

	return listed, nil
}

// SignIn records a browser sign-in. It creates the user on their first
// sign-in. It starts a login for an allowed user.
//
// Parameters:
//   - ctx: cancellation.
//   - identity: the verified sign-in's identity.
//   - client: the browser's User-Agent and address.
//
// Returns:
//   - Caller: the signed-in user and their new login.
//   - error: [ErrNoAccess] for a user who is disabled or has no role, or a
//     failed statement. A user refused access is recorded all the same.
func (s *Service) SignIn(ctx context.Context, identity *auth.Identity, client Client) (Caller, error) {
	now := s.cfg.Now()

	stored, created, err := s.cfg.Store.SeeUser(ctx, sightingOf(identity), now)
	if err != nil {
		return Caller{}, fmt.Errorf("users: %w", err)
	}

	if created {
		s.audit(ctx, identity.Subject, actionUserCreated, identity.Subject, string(identity.GroupRole))
	}

	user := userOf(&stored)
	if !user.Allowed() {
		return Caller{}, ErrNoAccess
	}

	limits, err := s.cfg.Limits.Limits(ctx)
	if err != nil {
		return Caller{}, fmt.Errorf("users: %w", err)
	}

	login := store.Login{
		Created: now, LastSeen: now, Expires: limits.Expiry(now, now), ID: newID(),
		Subject: identity.Subject, Kind: store.LoginBrowser, Issuer: identity.Issuer, LoginKey: identity.LoginKey,
		UserAgent: client.UserAgent, Address: client.Address, Revoked: false,
	}

	err = s.cfg.Store.CreateLogin(ctx, &login)
	if err != nil {
		return Caller{}, fmt.Errorf("users: %w", err)
	}

	return s.withAccess(ctx, &Caller{
		Access: access.Policy{}, User: user, Via: ViaBrowser, LoginID: login.ID, TokenID: "", ReadOnly: false,
	})
}

// allowed returns a user who may use gpsu.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//
// Returns:
//   - User: the user.
//   - error: [ErrNoAccess] or a failed query. [ErrNoAccess] covers a user
//     who does not exist or is disabled. It also covers a user with no
//     role.
func (s *Service) allowed(ctx context.Context, subject string) (User, error) {
	stored, found, err := s.cfg.Store.User(ctx, subject)
	if err != nil {
		return User{}, fmt.Errorf("users: %w", err)
	}

	user := userOf(&stored)
	if !found || !user.Allowed() {
		return User{}, ErrNoAccess
	}

	return user, nil
}

// audit records an action. It logs a failure to record it. The failure never
// undoes the action.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who acted.
//   - action: what happened.
//   - subject: the user it concerns.
//   - detail: context for it.
func (s *Service) audit(ctx context.Context, actor, action, subject, detail string) {
	err := s.cfg.Store.Audit(ctx, store.Event{
		Time: s.cfg.Now(), ID: 0, Actor: actor, Action: action, Server: "", Detail: subject + " " + detail,
	})
	if err != nil {
		s.cfg.Log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}
}

// withAccess adds what the caller's role may do. It also limits a personal
// API token that may only read.
//
// Parameters:
//   - ctx: cancellation.
//   - caller: the caller.
//
// Returns:
//   - Caller: the caller with its access.
//   - error: a failed query.
func (s *Service) withAccess(ctx context.Context, caller *Caller) (Caller, error) {
	policy, err := s.cfg.Access.Policy(ctx, caller.User.Role)
	if err != nil {
		return Caller{}, fmt.Errorf("users: %w", err)
	}

	caller.Access = policy
	caller.ReadOnly = caller.Via == ViaToken && policy.TokenAccess != access.TokenRole

	return *caller, nil
}

// issuedAfter reports a token issued after a sign-out everywhere. Tokens carry
// whole seconds. A token from the same second as the sign-out is therefore
// refused.
//
// Parameters:
//   - issued: when the token was issued.
//   - notBefore: the user's sign-out everywhere, or zero.
//
// Returns:
//   - bool: true when the token is still good.
func issuedAfter(issued, notBefore time.Time) bool {
	return notBefore.IsZero() || issued.Unix() > notBefore.Unix()
}

// newID returns a random identifier of 128 bits.
//
// Returns:
//   - string: the identifier.
func newID() string {
	return rand.Text()
}

// sightingOf converts an identity to what the store records of it.
//
// Parameters:
//   - identity: the identity.
//
// Returns:
//   - store.Sighting: the sighting.
func sightingOf(identity *auth.Identity) store.Sighting {
	return store.Sighting{
		Subject: identity.Subject, Name: identity.Name, Email: identity.Email, GroupRole: string(identity.GroupRole),
	}
}

// userOf converts a stored user. It decides their role.
//
// Parameters:
//   - stored: the stored user.
//
// Returns:
//   - User: the user.
func userOf(stored *store.User) User {
	role := auth.Role(stored.GroupRole)
	if stored.RoleOverride != "" {
		role = auth.Role(stored.RoleOverride)
	}

	return User{
		Created: stored.Created, LastSeen: stored.LastSeen, Subject: stored.Subject, Name: stored.Name,
		Email: stored.Email, Role: role, GroupRole: auth.Role(stored.GroupRole),
		RoleOverride: auth.Role(stored.RoleOverride), Disabled: stored.Disabled, Owner: false,
	}
}
