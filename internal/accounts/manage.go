// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Kind is where a user's sign-in comes from.
type Kind string

// Link is a one-time link that sets a local account's password.
type Link struct {
	// Expires is when it stops working.
	Expires time.Time

	// Secret is the link's secret. It is shown once and never stored.
	Secret secret.Secret
}

// Pending is a local account a setup link sets the password of.
type Pending struct {
	// Expires is when the link stops working.
	Expires time.Time

	// Username names the account.
	Username string

	// Name is the account's display name.
	Name string
}

// NewAccount is an admin's request for a local account.
type NewAccount struct {
	// Username names the account.
	Username string

	// Name is the display name, or "" for the username.
	Name string

	// Role is the account's role.
	Role auth.Role
}

// Password is a change of a user's own password.
type Password struct {
	// Current is the password now.
	Current secret.Secret

	// New is the new password.
	New secret.Secret

	// Confirm repeats the new password.
	Confirm secret.Secret
}

// Kinds of sign-in.
const (
	// KindProvider signs in through the identity provider.
	KindProvider Kind = "provider"

	// KindConfig is a local account from the configuration file.
	KindConfig Kind = "config"

	// KindPending is a local account made in the web UI that waits for its
	// password.
	KindPending Kind = "pending"

	// KindPassword is a local account made in the web UI with a password.
	KindPassword Kind = "password"
)

// SetupLinkLifetime is how long a setup link works.
const SetupLinkLifetime = 24 * time.Hour

// maxName is the longest display name, in characters.
const maxName = 100

// Audit actions.
const (
	actionUserCreated     = "user-created"
	actionLinkMade        = "setup-link-made"
	actionPasswordSet     = "password-set"
	actionPasswordChanged = "password-changed"
)

// Management errors.
var (
	// ErrTaken reports a username another user has.
	ErrTaken = errors.New("accounts: the username is taken")

	// ErrRole reports a role that is not viewer, operator, or admin.
	ErrRole = errors.New("accounts: the role is not viewer, operator, or admin")

	// ErrName reports a display name that is too long.
	ErrName = errors.New("accounts: the name is longer than 100 characters")

	// ErrLinkUsed reports a setup link that was used, replaced, or expired.
	ErrLinkUsed = errors.New("accounts: the setup link no longer works")

	// ErrMismatch reports a new password and its confirmation that differ.
	ErrMismatch = errors.New("accounts: the passwords differ")

	// ErrCurrent reports a wrong current password.
	ErrCurrent = errors.New("accounts: the current password is wrong")

	// ErrNotManaged reports a user whose password is not kept in the web UI.
	ErrNotManaged = errors.New("accounts: the user's password is not set in the web UI")

	// ErrOwnerProtected reports a link for the owner's account made by
	// someone else.
	ErrOwnerProtected = errors.New("accounts: only the owner can change the owner's account")

	// ErrNoStore reports a service without a store to keep accounts in.
	ErrNoStore = errors.New("accounts: no store keeps web UI accounts")
)

// Add adds a local account and returns its first setup link.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin's subject.
//   - account: the account to add.
//
// Returns:
//   - Link: the account's setup link.
//   - error: [ErrUsername], [ErrTaken], [ErrRole], [ErrName], or a failed
//     statement.
func (s *Service) Add(ctx context.Context, actor string, account NewAccount) (Link, error) {
	if s.store == nil {
		return Link{}, ErrNoStore
	}

	name := normalize(account.Username)
	display := strings.TrimSpace(account.Name)

	switch {
	case CheckUsername(name) != nil:
		return Link{}, CheckUsername(name)
	case !account.Role.Valid():
		return Link{}, ErrRole
	case len([]rune(display)) > maxName:
		return Link{}, ErrName
	default:
	}

	if _, configured := s.accounts[name]; configured {
		return Link{}, ErrTaken
	}

	if display == "" {
		display = name
	}

	now := s.now()
	link, hash := newLink(now)

	err := s.store.CreateAccount(ctx, &store.NewAccount{
		Account: store.Account{
			Created: now, Changed: time.Time{}, Subject: Subject(name), Username: name, CreatedBy: actor,
			PasswordHash: "",
		},
		Link: store.SetupLink{Created: now, Expires: link.Expires, Subject: Subject(name), SecretHash: hash},
		Name: display, Role: string(account.Role),
	})
	if errors.Is(err, store.ErrTaken) {
		return Link{}, ErrTaken
	}

	if err != nil {
		return Link{}, wrap(err)
	}

	s.audit(ctx, actor, actionUserCreated, name)

	return link, nil
}

// ChangePassword changes a user's own password. Their other logins end.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//   - loginID: the login making the change, which stays signed in.
//   - change: the current and new passwords.
//
// Returns:
//   - error: [ErrNotManaged], [ErrMismatch], [ErrCurrent], a
//     [*ThrottledError], an error from [password.Check], or a failed
//     statement.
func (s *Service) ChangePassword(ctx context.Context, subject, loginID string, change *Password) error {
	if s.store == nil {
		return ErrNotManaged
	}

	account, found, err := s.store.AccountOf(ctx, subject)
	if err != nil {
		return wrap(err)
	}

	if !found || account.PasswordHash == "" {
		return ErrNotManaged
	}

	hash, err := newHash(change.New, change.Confirm)
	if err != nil {
		return err
	}

	_, err = s.SignIn(ctx, account.Username, change.Current)
	if errors.Is(err, ErrRefused) {
		return ErrCurrent
	}

	if err != nil {
		return err
	}

	err = s.store.ChangePassword(ctx, subject, hash.String(), s.now(), loginID)
	if err != nil {
		return wrap(err)
	}

	s.audit(ctx, subject, actionPasswordChanged, account.Username)

	return nil
}

// CompleteSetup sets a password through a setup link. The link stops
// working. Every earlier login and token of the account's user ends.
//
// Parameters:
//   - ctx: cancellation.
//   - linkSecret: the link's secret.
//   - typed: the new password.
//   - confirm: the new password again.
//
// Returns:
//   - auth.Identity: the account's identity, to sign in with.
//   - error: [ErrLinkUsed], [ErrMismatch], an error from [password.Check],
//     or a failed statement.
func (s *Service) CompleteSetup(ctx context.Context, linkSecret, typed, confirm secret.Secret) (auth.Identity, error) {
	if s.store == nil {
		return auth.Identity{}, ErrLinkUsed
	}

	pending, err := s.Setup(ctx, linkSecret)
	if err != nil {
		return auth.Identity{}, err
	}

	hash, err := newHash(typed, confirm)
	if err != nil {
		return auth.Identity{}, err
	}

	now := s.now()

	subject, err := s.store.UseSetupLink(ctx, hashOf(linkSecret), hash.String(), now)
	if errors.Is(err, store.ErrNotFound) {
		return auth.Identity{}, ErrLinkUsed
	}

	if err != nil {
		return auth.Identity{}, wrap(err)
	}

	s.audit(ctx, subject, actionPasswordSet, pending.Username)

	return auth.Identity{
		IssuedAt: now, Expires: time.Time{}, Subject: subject, Issuer: auth.LocalIssuer, Name: pending.Name,
		Email: "", GroupRole: "", LoginKey: "",
	}, nil
}

// Kind says where a user's sign-in comes from.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//
// Returns:
//   - Kind: where it comes from.
//   - error: a failed query.
func (s *Service) Kind(ctx context.Context, subject string) (Kind, error) {
	username, local := strings.CutPrefix(subject, auth.LocalPrefix)
	if !local {
		return KindProvider, nil
	}

	if _, ok := s.accounts[username]; ok {
		return KindConfig, nil
	}

	if s.store == nil {
		return KindConfig, nil
	}

	account, found, err := s.store.AccountOf(ctx, subject)
	if err != nil {
		return "", wrap(err)
	}

	return kindOf(account, found), nil
}

// Kinds says where each local account's sign-in comes from. A user missing
// from the map signs in through the identity provider.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - map[string]Kind: each local account's kind by subject.
//   - error: a failed query.
func (s *Service) Kinds(ctx context.Context) (map[string]Kind, error) {
	kinds := make(map[string]Kind, len(s.accounts))

	for name := range s.accounts {
		kinds[Subject(name)] = KindConfig
	}

	if s.store == nil {
		return kinds, nil
	}

	stored, err := s.store.Accounts(ctx)
	if err != nil {
		return nil, wrap(err)
	}

	for _, account := range stored {
		if _, configured := kinds[account.Subject]; !configured {
			kinds[account.Subject] = kindOf(account, true)
		}
	}

	return kinds, nil
}

// ResetLink makes a new setup link for a local account made in the web UI.
// It replaces the account's earlier link. The password stays as it is until
// the link is used.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin's subject.
//   - subject: the account's user.
//
// Returns:
//   - Link: the new link.
//   - error: [ErrNotManaged], [ErrOwnerProtected] for the owner's account
//     when someone else asks, or a failed statement.
func (s *Service) ResetLink(ctx context.Context, actor, subject string) (Link, error) {
	kind, err := s.Kind(ctx, subject)
	if err != nil {
		return Link{}, err
	}

	err = s.guardOwner(ctx, actor, subject)
	if err != nil {
		return Link{}, err
	}

	if kind != KindPending && kind != KindPassword {
		return Link{}, ErrNotManaged
	}

	now := s.now()
	link, hash := newLink(now)

	err = s.store.SaveSetupLink(ctx, &store.SetupLink{
		Created: now, Expires: link.Expires, Subject: subject, SecretHash: hash,
	})
	if err != nil {
		return Link{}, wrap(err)
	}

	s.audit(ctx, actor, actionLinkMade, strings.TrimPrefix(subject, auth.LocalPrefix))

	return link, nil
}

// Setup returns the account a setup link sets the password of.
//
// Parameters:
//   - ctx: cancellation.
//   - linkSecret: the link's secret.
//
// Returns:
//   - Pending: the account.
//   - error: [ErrLinkUsed] for a link that no longer works, or a failed
//     query.
func (s *Service) Setup(ctx context.Context, linkSecret secret.Secret) (Pending, error) {
	if s.store == nil || linkSecret == "" {
		return Pending{}, ErrLinkUsed
	}

	link, found, err := s.store.SetupLink(ctx, hashOf(linkSecret), s.now())
	if err != nil {
		return Pending{}, wrap(err)
	}

	if !found {
		return Pending{}, ErrLinkUsed
	}

	account, _, err := s.store.AccountOf(ctx, link.Subject)
	if err != nil {
		return Pending{}, wrap(err)
	}

	user, _, err := s.store.User(ctx, link.Subject)
	if err != nil {
		return Pending{}, wrap(err)
	}

	return Pending{Expires: link.Expires, Username: account.Username, Name: user.Name}, nil
}

// guardOwner refuses a change to the owner's account by someone else.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who makes the change.
//   - subject: the account changed.
//
// Returns:
//   - error: [ErrOwnerProtected], or a failed query.
func (s *Service) guardOwner(ctx context.Context, actor, subject string) error {
	if actor == subject || s.owners == nil {
		return nil
	}

	owner, err := s.owners.Owner(ctx)
	if err != nil {
		return wrap(err)
	}

	if owner == subject {
		return ErrOwnerProtected
	}

	return nil
}

// audit records an action. A failure to record it is logged. The change it
// records has already happened.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who did it.
//   - action: what they did.
//   - detail: the account's username.
func (s *Service) audit(ctx context.Context, actor, action, detail string) {
	err := s.store.Audit(ctx, store.Event{
		Time: s.now(), ID: 0, Actor: actor, Action: action, Server: "", Detail: detail,
	})
	if err != nil && s.log != nil {
		s.log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}
}

// hashOf returns the SHA-256 of a link's secret, as the store keeps it.
//
// Parameters:
//   - linkSecret: the secret.
//
// Returns:
//   - []byte: the hash.
func hashOf(linkSecret secret.Secret) []byte {
	sum := sha256.Sum256([]byte(linkSecret.Reveal()))

	return sum[:]
}

// kindOf says whether a stored account waits for its password.
//
// Parameters:
//   - account: the account.
//   - found: whether the store had it.
//
// Returns:
//   - Kind: the account's kind. A local subject the store lacks is from the
//     configuration file.
func kindOf(account store.Account, found bool) Kind {
	switch {
	case !found:
		return KindConfig
	case account.PasswordHash == "":
		return KindPending
	default:
		return KindPassword
	}
}

// newHash checks a new password against its confirmation and hashes it.
//
// Parameters:
//   - typed: the new password.
//   - confirm: the new password again.
//
// Returns:
//   - password.Hash: the hash.
//   - error: [ErrMismatch], or an error from [password.Check].
func newHash(typed, confirm secret.Secret) (password.Hash, error) {
	if typed.Reveal() != confirm.Reveal() {
		return password.Hash{}, ErrMismatch
	}

	hash, err := password.New(typed)
	if err != nil {
		return password.Hash{}, fmt.Errorf("accounts: %w", err)
	}

	return hash, nil
}

// newLink makes a setup link's secret and the hash the store keeps.
//
// Parameters:
//   - now: the current time.
//
// Returns:
//   - Link: the link.
//   - []byte: the SHA-256 of its secret.
func newLink(now time.Time) (Link, []byte) {
	linkSecret := secret.Secret(rand.Text())

	return Link{Expires: now.Add(SetupLinkLifetime), Secret: linkSecret}, hashOf(linkSecret)
}
