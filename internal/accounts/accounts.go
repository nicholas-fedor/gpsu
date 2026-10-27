// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package accounts

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Store keeps the local accounts and their users.
// [store.Store] implements it.
type Store interface {
	// Account returns a local account by username.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - username: the username.
	//
	// Returns:
	//   - store.Account: the account.
	//   - bool: false when no account has the username.
	//   - error: a failed query.
	Account(ctx context.Context, username string) (store.Account, bool, error)

	// AccountOf returns a user's local account.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//
	// Returns:
	//   - store.Account: the account.
	//   - bool: false when the user has no local account in the store.
	//   - error: a failed query.
	AccountOf(ctx context.Context, subject string) (store.Account, bool, error)

	// Accounts returns every local account by username.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - []store.Account: the accounts.
	//   - error: a failed query.
	Accounts(ctx context.Context) ([]store.Account, error)

	// ChangePassword sets a password. Every other login of the user ends.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//   - passwordHash: the new hash.
	//   - now: the current time.
	//   - keep: the login that stays signed in.
	//
	// Returns:
	//   - error: [store.ErrNotFound], or a failed statement.
	ChangePassword(ctx context.Context, subject, passwordHash string, now time.Time, keep string) error

	// CreateAccount adds a local account with its user and setup link.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - account: the account.
	//
	// Returns:
	//   - error: [store.ErrTaken], or a failed statement.
	CreateAccount(ctx context.Context, account *store.NewAccount) error

	// SaveSetupLink stores a setup link in place of the account's earlier
	// one.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - link: the link.
	//
	// Returns:
	//   - error: [store.ErrNotFound], or a failed statement.
	SaveSetupLink(ctx context.Context, link *store.SetupLink) error

	// SetupLink returns a setup link while it works.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - secretHash: the SHA-256 of the link's secret.
	//   - now: the current time.
	//
	// Returns:
	//   - store.SetupLink: the link.
	//   - bool: false for a link that does not exist or has expired.
	//   - error: a failed query.
	SetupLink(ctx context.Context, secretHash []byte, now time.Time) (store.SetupLink, bool, error)

	// UseSetupLink sets a password through a setup link.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - secretHash: the SHA-256 of the link's secret.
	//   - passwordHash: the new hash.
	//   - now: the current time.
	//
	// Returns:
	//   - string: the account's subject.
	//   - error: [store.ErrNotFound], or a failed statement.
	UseSetupLink(ctx context.Context, secretHash []byte, passwordHash string, now time.Time) (string, error)

	// User returns a user.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//
	// Returns:
	//   - store.User: the user.
	//   - bool: false when there is none.
	//   - error: a failed query.
	User(ctx context.Context, subject string) (store.User, bool, error)

	// Audit appends an event to the audit log.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - event: the event.
	//
	// Returns:
	//   - error: a failed insert.
	Audit(ctx context.Context, event store.Event) error
}

// Logger records what the service could not do.
type Logger interface {
	// Warn records a failure that needs attention.
	//
	// Parameters:
	//   - ctx: the request scope.
	//   - msg: the static message.
	//   - args: key-value pairs.
	Warn(ctx context.Context, msg string, args ...any)
}

// Owners says who owns gpsu. [store.Store] implements it.
type Owners interface {
	// Owner returns the subject of the user who owns gpsu.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - string: the owner's subject, or "" when gpsu has none.
	//   - error: a failed query.
	Owner(ctx context.Context) (string, error)
}

// Limits say how failed sign-ins slow a username down. [signin.Service]
// implements it.
type Limits interface {
	// Limits returns the limits in force.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - signin.Limits: the limits.
	//   - error: a failed query.
	Limits(ctx context.Context) (signin.Limits, error)
}

// Config configures the service.
type Config struct {
	// Limits say how failed sign-ins slow a username down.
	Limits Limits

	// Store keeps the accounts and their users. Without it, no account signs
	// in.
	Store Store

	// Owners says who owns gpsu, or is nil without a store.
	Owners Owners

	// Factors checks second factors, or is nil without them.
	Factors Factors

	// Passkeys checks and changes passkeys, or is nil without them.
	Passkeys Passkeys

	// Log records a failure to write the audit log, or is nil.
	Log Logger

	// Now returns the current time.
	Now func() time.Time
}

// Service signs users in to local accounts and manages them.
type Service struct {
	// limits say how failed sign-ins slow a username down.
	limits Limits

	// store keeps the accounts, or is nil.
	store Store

	// owners says who owns gpsu, or is nil.
	owners Owners

	// factors checks second factors, or is nil.
	factors Factors

	// passkeys checks and changes passkeys, or is nil.
	passkeys Passkeys

	// log records a failure to write the audit log, or is nil.
	log Logger

	// throttle slows usernames that keep failing.
	throttle *throttle

	// hashing limits how many hashes are computed at once.
	hashing chan struct{}

	// now returns the current time.
	now func() time.Time

	// standIn is checked for an unknown username.
	standIn password.Hash
}

// ThrottledError reports a username that must wait before its next attempt.
type ThrottledError struct {
	// Wait is how long until the next attempt.
	Wait time.Duration
}

// concurrentHashes is how many hashes are computed at once.
const concurrentHashes = 2

// maxUsername is the longest username.
const maxUsername = 64

// keyError is the log key of an error.
const keyError = "error"

// Errors.
var (
	// ErrRefused reports a wrong username or password, without saying which.
	ErrRefused = errors.New("accounts: wrong username or password")

	// ErrThrottled reports a username that must wait. A [*ThrottledError]
	// says how long.
	ErrThrottled = errors.New("accounts: too many failed sign-ins")

	// ErrUsername reports a username that breaks the rules.
	ErrUsername = errors.New("accounts: a username is 1 to 64 lowercase letters, digits, dots, dashes, or underscores")
)

// usernamePattern is what a username may hold. It starts with a letter or
// digit.
var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// New returns a service over the store.
//
// Parameters:
//   - cfg: the store, the logger, and the clock.
//
// Returns:
//   - *Service: the service.
//   - error: a failure to make the stand-in hash.
func New(cfg *Config) (*Service, error) {
	standIn, err := password.New(secret.Secret(rand.Text()))
	if err != nil {
		return nil, fmt.Errorf("accounts: stand-in hash: %w", err)
	}

	now := cfg.Now
	if now == nil {
		now = time.Now
	}

	return &Service{
		limits: cfg.Limits, store: cfg.Store, owners: cfg.Owners, factors: cfg.Factors, passkeys: cfg.Passkeys,
		log: cfg.Log, throttle: newThrottle(),
		hashing: make(chan struct{}, concurrentHashes),
		now:     now, standIn: standIn,
	}, nil
}

// CheckUsername checks a username against the rules.
//
// Parameters:
//   - username: the username.
//
// Returns:
//   - error: [ErrUsername] when it breaks them.
func CheckUsername(username string) error {
	if len(username) > maxUsername || !usernamePattern.MatchString(username) {
		return fmt.Errorf("%w: %q", ErrUsername, username)
	}

	return nil
}

// Subject returns a local account's subject.
//
// Parameters:
//   - username: the account's username.
//
// Returns:
//   - string: the subject.
func Subject(username string) string {
	return auth.LocalPrefix + username
}

// Username returns a local account's username from its subject.
//
// Parameters:
//   - subject: the account's subject.
//
// Returns:
//   - string: the username.
func Username(subject string) string {
	return strings.TrimPrefix(subject, auth.LocalPrefix)
}

// Error describes the wait.
//
// Returns:
//   - string: the message.
func (e *ThrottledError) Error() string {
	return fmt.Sprintf("%s: wait %s", ErrThrottled, e.Wait.Round(time.Second))
}

// Is matches [ErrThrottled].
//
// Parameters:
//   - target: the error compared.
//
// Returns:
//   - bool: true for [ErrThrottled].
func (*ThrottledError) Is(target error) bool {
	return target == ErrThrottled
}

// Known reports whether a username names an account.
//
// Parameters:
//   - ctx: cancellation.
//   - username: the username, as typed.
//
// Returns:
//   - bool: true when it names one.
func (s *Service) Known(ctx context.Context, username string) bool {
	name := normalize(username)

	if s.store == nil {
		return false
	}

	_, found, err := s.store.Account(ctx, name)

	return err == nil && found
}

// SignIn checks a username and password against the accounts that have a
// password. A right password clears the username's failures unless a code
// follows. Retyping it then never resets the count of wrong codes.
//
// Parameters:
//   - ctx: cancellation while waiting to compute the hash.
//   - username: the username, as typed. Case and surrounding space are
//     ignored.
//   - typed: the password.
//
// Returns:
//   - auth.Identity: the account's identity.
//   - error: [ErrRefused], a [*ThrottledError], ctx's error, or a failed
//     query.
func (s *Service) SignIn(ctx context.Context, username string, typed secret.Secret) (auth.Identity, error) {
	name := normalize(username)

	limits, err := s.limits.Limits(ctx)
	if err != nil {
		return auth.Identity{}, wrap(err)
	}

	wait := s.throttle.wait(name, s.now(), &limits)
	if wait > 0 {
		return auth.Identity{}, &ThrottledError{Wait: wait}
	}

	identity, hash, known, err := s.lookup(ctx, name)
	if err != nil {
		return auth.Identity{}, err
	}

	if !known {
		hash = s.standIn
	}

	matched, err := s.verify(ctx, hash, typed)
	if err != nil {
		return auth.Identity{}, err
	}

	if !known || !matched {
		s.throttle.fail(name, s.now())

		return auth.Identity{}, ErrRefused
	}

	next, err := s.NextStep(ctx, identity.Subject)
	if err != nil {
		return auth.Identity{}, err
	}

	if next != StepCode {
		s.throttle.forget(name)
	}

	identity.IssuedAt = s.now()

	return identity, nil
}

// lookup finds an account by username and the hash to check against.
//
// Parameters:
//   - ctx: cancellation.
//   - name: the normalized username.
//
// Returns:
//   - auth.Identity: the account's identity, without its time.
//   - password.Hash: its hash.
//   - bool: false for no account, or one still waiting for setup.
//   - error: a failed query.
func (s *Service) lookup(ctx context.Context, name string) (auth.Identity, password.Hash, bool, error) {
	identity := auth.Identity{
		IssuedAt: time.Time{}, Expires: time.Time{}, Subject: Subject(name), Issuer: auth.LocalIssuer, Name: name,
		Email: "", GroupRole: "", LoginKey: "",
	}

	if s.store == nil {
		return identity, password.Hash{}, false, nil
	}

	account, found, err := s.store.Account(ctx, name)
	if err != nil || !found || account.PasswordHash == "" {
		return identity, password.Hash{}, false, wrap(err)
	}

	hash, err := password.Parse(account.PasswordHash)
	if err != nil {
		return identity, password.Hash{}, false, fmt.Errorf("accounts: stored hash of %s: %w", name, err)
	}

	user, _, err := s.store.User(ctx, account.Subject)
	if err != nil {
		return identity, password.Hash{}, false, wrap(err)
	}

	if user.Name != "" {
		identity.Name = user.Name
	}

	return identity, hash, true, nil
}

// verify checks a password against a hash. It waits for a hashing slot
// first.
//
// Parameters:
//   - ctx: cancellation while waiting.
//   - hash: the hash.
//   - typed: the password.
//
// Returns:
//   - bool: true when it matches.
//   - error: ctx's error.
func (s *Service) verify(ctx context.Context, hash password.Hash, typed secret.Secret) (bool, error) {
	select {
	case s.hashing <- struct{}{}:
	case <-ctx.Done():
		return false, fmt.Errorf("accounts: wait to check a password: %w", ctx.Err())
	}

	defer func() { <-s.hashing }()

	return hash.Verify(typed), nil
}

// normalize folds a typed username to the form accounts are kept under.
//
// Parameters:
//   - username: the username, as typed.
//
// Returns:
//   - string: the username, lowercase and trimmed, cut at [maxUsername].
func normalize(username string) string {
	name := strings.ToLower(strings.TrimSpace(username))
	if len(name) > maxUsername {
		name = name[:maxUsername]
	}

	return name
}

// wrap adds the package's context to a store error.
//
// Parameters:
//   - err: the error, or nil.
//
// Returns:
//   - error: the wrapped error, or nil.
func wrap(err error) error {
	if err == nil {
		return nil
	}

	return fmt.Errorf("accounts: %w", err)
}
