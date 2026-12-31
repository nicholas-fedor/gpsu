// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package owner

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Store keeps the users and who owns gpsu. [store.Store] implements it.
type Store interface {
	// Owner returns the subject of the user who owns gpsu.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - string: the owner's subject, or "" when gpsu has none.
	//   - error: a failed query.
	Owner(ctx context.Context) (string, error)

	// EligibleOwners returns every user who may own gpsu.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - []string: their subjects in order.
	//   - error: a failed query.
	EligibleOwners(ctx context.Context) ([]string, error)

	// ClaimOwner makes a user the owner when gpsu has none.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//   - at: when.
	//
	// Returns:
	//   - error: [store.ErrOwned], [store.ErrOwnerTarget], or a failed
	//     statement.
	ClaimOwner(ctx context.Context, subject string, at time.Time) error

	// CreateOwner makes the first owner's account and makes them the owner.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - account: the owner's account.
	//
	// Returns:
	//   - error: [store.ErrOwned], [store.ErrTaken], or a failed statement.
	CreateOwner(ctx context.Context, account *store.NewOwner) error

	// RestoreOwner enables the owner and gives them the admin role. It deletes
	// their second factors: their app, passkeys, and recovery codes.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the owner.
	//
	// Returns:
	//   - error: [store.ErrNotOwner], [store.ErrOwnerTarget] for an owner
	//     without a local account, or a failed statement.
	RestoreOwner(ctx context.Context, subject string) error

	// AccountOf returns a local account by its user's subject.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//
	// Returns:
	//   - store.Account: the account.
	//   - bool: false when the user has none.
	//   - error: a failed query.
	AccountOf(ctx context.Context, subject string) (store.Account, bool, error)

	// SaveSetupLink stores a setup link for a local account.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who makes the link.
	//   - link: the link.
	//
	// Returns:
	//   - error: [store.ErrOwnerProtected], or a failed statement.
	SaveSetupLink(ctx context.Context, actor string, link *store.SetupLink) error

	// Audit records an event.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - event: the event.
	//
	// Returns:
	//   - error: a failed statement.
	Audit(ctx context.Context, event store.Event) error
}

// Logger records what the service does.
type Logger interface {
	// Info records progress.
	//
	// Parameters:
	//   - ctx: the request's context.
	//   - msg: the static message.
	//   - args: key-value pairs.
	Info(ctx context.Context, msg string, args ...any)

	// Warn records a failure that gpsu works around.
	//
	// Parameters:
	//   - ctx: the request's context.
	//   - msg: the static message.
	//   - args: key-value pairs.
	Warn(ctx context.Context, msg string, args ...any)
}

// Config configures the service.
type Config struct {
	// Store keeps the users and who owns gpsu.
	Store Store

	// Log records what the service does.
	Log Logger

	// Now returns the current time.
	Now func() time.Time
}

// Setup is what the setup page sends.
type Setup struct {
	// Code is the setup code from the log.
	Code secret.Secret

	// Password is the owner's new password.
	Password secret.Secret

	// Confirm repeats it.
	Confirm secret.Secret

	// Username names the owner's account.
	Username string

	// Name is the owner's display name, or "" for the username.
	Name string
}

// Service makes sure one admin owns gpsu.
type Service struct {
	// cfg is the configuration.
	cfg Config

	// codeHash is the SHA-256 of the setup code, or nil when no setup waits.
	codeHash []byte

	// mu guards codeHash.
	mu sync.Mutex
}

// Shape of a setup code.
const (
	// codeGroups is how many groups of characters a setup code has.
	codeGroups = 5

	// groupLength is how many characters each group has. Five groups of
	// four base32 characters hold 100 random bits.
	groupLength = 4
)

// Audit actions and log keys.
const (
	// actionClaimed records the only eligible admin made the owner.
	actionClaimed = "owner-claimed"

	// actionSetUp records the owner's account made by setup.
	actionSetUp = "owner-set-up"

	// keyCode is the log key of the setup code.
	keyCode = "setup_code"

	// keyOwner is the log key of the owner.
	keyOwner = "owner"

	// keyError is the log key of an error.
	keyError = "error"
)

// Errors.
var (
	// ErrCode reports a setup code that is wrong.
	ErrCode = errors.New("owner: the setup code is wrong")

	// ErrDone reports a setup after gpsu has an owner.
	ErrDone = errors.New("owner: gpsu already has an owner")
)

// New returns a service.
//
// Parameters:
//   - cfg: the store, the logger, and the clock.
//
// Returns:
//   - *Service: the service.
func New(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	return &Service{cfg: cfg, codeHash: nil, mu: sync.Mutex{}}
}

// Complete sets up the owner's account with the setup code. The account is an
// admin with a local password. It then owns gpsu. The code stops working.
//
// Parameters:
//   - ctx: cancellation.
//   - setup: the code, the username, and the password.
//
// Returns:
//   - auth.Identity: the owner's identity, to sign them in.
//   - error: [ErrDone], [ErrCode], [accounts.ErrUsername],
//     [accounts.ErrMismatch], [accounts.ErrTaken], a password error from
//     [password.New], or a failed statement.
func (s *Service) Complete(ctx context.Context, setup *Setup) (auth.Identity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.codeHash == nil {
		return auth.Identity{}, ErrDone
	}

	if subtle.ConstantTimeCompare(hashOf(setup.Code), s.codeHash) != 1 {
		return auth.Identity{}, ErrCode
	}

	username := strings.ToLower(strings.TrimSpace(setup.Username))

	hash, err := checked(username, setup)
	if err != nil {
		return auth.Identity{}, err
	}

	name := strings.TrimSpace(setup.Name)
	if name == "" {
		name = username
	}

	now := s.cfg.Now()
	subject := accounts.Subject(username)

	err = s.cfg.Store.CreateOwner(ctx, &store.NewOwner{
		Created: now, Subject: subject, Username: username, Name: name, PasswordHash: hash.String(),
	})

	switch {
	case errors.Is(err, store.ErrOwned):
		s.codeHash = nil

		return auth.Identity{}, ErrDone
	case errors.Is(err, store.ErrTaken):
		return auth.Identity{}, accounts.ErrTaken
	case err != nil:
		return auth.Identity{}, fmt.Errorf("owner: %w", err)
	default:
	}

	s.codeHash = nil
	s.audit(ctx, subject, actionSetUp, username)

	return auth.Identity{
		IssuedAt: now, Expires: time.Time{}, Subject: subject, Issuer: auth.LocalIssuer, Name: name, Email: "",
		GroupRole: "", LoginKey: "",
	}, nil
}

// Pending reports that gpsu waits for its owner to be set up.
//
// Returns:
//   - bool: true while a setup code works.
func (s *Service) Pending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.codeHash != nil
}

// Start makes sure gpsu has an owner, or a way to set one up. When gpsu has
// no owner and exactly one eligible admin, that admin becomes the owner.
// Otherwise it makes a new setup code and prints it in the log.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: a failed query or statement.
func (s *Service) Start(ctx context.Context) error {
	owner, err := s.cfg.Store.Owner(ctx)
	if err != nil || owner != "" {
		return wrap(err)
	}

	eligible, err := s.cfg.Store.EligibleOwners(ctx)
	if err != nil {
		return wrap(err)
	}

	if len(eligible) == 1 {
		err = s.cfg.Store.ClaimOwner(ctx, eligible[0], s.cfg.Now())
		if err != nil {
			return wrap(err)
		}

		s.audit(ctx, eligible[0], actionClaimed, "")
		s.cfg.Log.Info(ctx, "gpsu's only eligible admin now owns it", keyOwner, eligible[0])

		return nil
	}

	code := newCode()

	s.mu.Lock()

	s.codeHash = hashOf(code)
	s.mu.Unlock()

	// The setup code is the one secret gpsu logs. It works only until setup
	// is done. Each start replaces it.
	s.cfg.Log.Info(ctx, "gpsu has no owner. Enter this setup code on the sign-in page to set one up",
		keyCode, code.Reveal())

	return nil
}

// audit records an event. It logs a failure to record it.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who.
//   - action: what happened.
//   - detail: the account, or "".
func (s *Service) audit(ctx context.Context, actor, action, detail string) {
	err := s.cfg.Store.Audit(ctx, store.Event{
		Time: s.cfg.Now(), ID: 0, Actor: actor, Action: action, Server: "", Detail: detail,
	})
	if err != nil {
		s.cfg.Log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}
}

// checked checks the setup's username and passwords and hashes the password.
//
// Parameters:
//   - username: the normalized username.
//   - setup: the setup.
//
// Returns:
//   - password.Hash: the password's hash.
//   - error: [accounts.ErrUsername], [accounts.ErrMismatch], or a password
//     error from [password.New].
func checked(username string, setup *Setup) (password.Hash, error) {
	err := accounts.CheckUsername(username)
	if err != nil {
		return password.Hash{}, fmt.Errorf("owner: %w", err)
	}

	if subtle.ConstantTimeCompare([]byte(setup.Password.Reveal()), []byte(setup.Confirm.Reveal())) != 1 {
		return password.Hash{}, accounts.ErrMismatch
	}

	hash, err := password.New(setup.Password)
	if err != nil {
		return password.Hash{}, fmt.Errorf("owner: %w", err)
	}

	return hash, nil
}

// hashOf returns the SHA-256 of a setup code. Case, spaces, and dashes are
// ignored.
//
// Parameters:
//   - code: the code as typed.
//
// Returns:
//   - []byte: the hash.
func hashOf(code secret.Secret) []byte {
	normalized := strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}

		return r
	}, strings.ToUpper(code.Reveal()))

	sum := sha256.Sum256([]byte(normalized))

	return sum[:]
}

// newCode makes a setup code of five groups of four base32 characters.
//
// Returns:
//   - secret.Secret: the code, such as K7QF-2MXR-9WTD-4HBN-QP3Z.
func newCode() secret.Secret {
	random := rand.Text()
	groups := make([]string, 0, codeGroups)

	for i := range codeGroups {
		groups = append(groups, random[i*groupLength:(i+1)*groupLength])
	}

	return secret.Secret(strings.Join(groups, "-"))
}

// wrap prefixes a store error with the package's name.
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

	return fmt.Errorf("owner: %w", err)
}
