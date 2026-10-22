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
)

// Account is a local account.
type Account struct {
	// Username names the account. It is lowercase.
	Username string

	// Role is the role the account starts with. An admin may set another
	// in gpsu.
	Role auth.Role

	// Hash is the account's password hash.
	Hash password.Hash
}

// Service signs users in to local accounts.
type Service struct {
	// accounts are the accounts by username.
	accounts map[string]Account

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

// New returns a service over the given accounts.
//
// Parameters:
//   - accounts: the accounts, with distinct valid usernames.
//
// Returns:
//   - *Service: the service.
//   - error: [ErrUsername] for an invalid username, or a duplicate.
func New(accounts []Account) (*Service, error) {
	byName := make(map[string]Account, len(accounts))

	for _, account := range accounts {
		err := CheckUsername(account.Username)
		if err != nil {
			return nil, err
		}

		if _, taken := byName[account.Username]; taken {
			return nil, fmt.Errorf("%w: %q is used twice", ErrUsername, account.Username)
		}

		byName[account.Username] = account
	}

	standIn, err := password.New(secret.Secret(rand.Text()))
	if err != nil {
		return nil, fmt.Errorf("accounts: stand-in hash: %w", err)
	}

	return &Service{
		accounts: byName, throttle: newThrottle(), hashing: make(chan struct{}, concurrentHashes),
		standIn: standIn, now: time.Now,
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
//   - username: the username, as typed.
//
// Returns:
//   - bool: true when it names one.
func (s *Service) Known(username string) bool {
	_, ok := s.accounts[strings.ToLower(strings.TrimSpace(username))]

	return ok
}

// SignIn checks a username and password.
//
// Parameters:
//   - ctx: cancellation while waiting to compute the hash.
//   - username: the username, as typed. Case and surrounding space are
//     ignored.
//   - typed: the password.
//
// Returns:
//   - auth.Identity: the account's identity.
//   - error: [ErrRefused], a [*ThrottledError], or ctx's error.
func (s *Service) SignIn(ctx context.Context, username string, typed secret.Secret) (auth.Identity, error) {
	name := strings.ToLower(strings.TrimSpace(username))
	if len(name) > maxUsername {
		name = name[:maxUsername]
	}

	wait := s.throttle.wait(name, s.now())
	if wait > 0 {
		return auth.Identity{}, &ThrottledError{Wait: wait}
	}

	account, known := s.accounts[name]

	hash := s.standIn
	if known {
		hash = account.Hash
	}

	select {
	case s.hashing <- struct{}{}:
	case <-ctx.Done():
		return auth.Identity{}, fmt.Errorf("accounts: wait to sign in: %w", ctx.Err())
	}

	matched := hash.Verify(typed)

	<-s.hashing

	now := s.now()

	if !known || !matched {
		s.throttle.fail(name, now)

		return auth.Identity{}, ErrRefused
	}

	s.throttle.forget(name)

	return auth.Identity{
		IssuedAt: now, Expires: time.Time{}, Subject: Subject(name), Issuer: auth.LocalIssuer, Name: name,
		Email: "", GroupRole: account.Role, LoginKey: "",
	}, nil
}
