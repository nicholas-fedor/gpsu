// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package factors

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/totp"
)

// Store keeps the second factors. [store.Store] implements it.
type Store interface {
	// ConfirmTOTP confirms an app and replaces the recovery codes.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - step: the step of the code entered.
	//   - at: when.
	//   - codes: the SHA-256 of each new recovery code.
	//
	// Returns:
	//   - error: [store.ErrNotFound] without a secret waiting, or a failed
	//     statement.
	ConfirmTOTP(ctx context.Context, subject string, step uint64, at time.Time, codes [][]byte) error

	// DeleteSecondFactors deletes an account's app, passkeys, and recovery
	// codes.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who deletes them.
	//   - subject: the account's user.
	//
	// Returns:
	//   - error: [store.ErrOwnerProtected], or a failed statement.
	DeleteSecondFactors(ctx context.Context, actor, subject string) error

	// DeleteTOTP deletes an account's app. The recovery codes go too once
	// the account has no passkey.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//
	// Returns:
	//   - error: a failed statement.
	DeleteTOTP(ctx context.Context, subject string) error

	// PutPendingTOTP keeps a new app's secret until it is confirmed.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - factor: the account's user, its sealed secret, and when.
	//
	// Returns:
	//   - error: [store.ErrConfirmed], or a failed statement.
	PutPendingTOTP(ctx context.Context, factor *store.TOTPFactor) error

	// ResealTOTP replaces an app's encrypted secret.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - keyID: the key that encrypted the new copy.
	//   - sealed: the new copy.
	//
	// Returns:
	//   - error: a failed statement.
	ResealTOTP(ctx context.Context, subject, keyID string, sealed []byte) error

	// TOTP returns an account's app.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//
	// Returns:
	//   - store.TOTPFactor: the app.
	//   - bool: false without one.
	//   - error: a failed query.
	TOTP(ctx context.Context, subject string) (store.TOTPFactor, bool, error)

	// TOTPFactors returns every app.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - []store.TOTPFactor: the apps.
	//   - error: a failed query.
	TOTPFactors(ctx context.Context) ([]store.TOTPFactor, error)

	// UseTOTPStep records a confirmed app's code as used.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - step: the step of the code.
	//   - at: when.
	//
	// Returns:
	//   - bool: true when the step was after the last one used.
	//   - error: a failed statement.
	UseTOTPStep(ctx context.Context, subject string, step uint64, at time.Time) (bool, error)
}

// CodeStore keeps the recovery codes. [store.Store] implements it.
type CodeStore interface {
	// RecoveryCodesLeft counts an account's unused recovery codes.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//
	// Returns:
	//   - int: the count.
	//   - error: a failed query.
	RecoveryCodesLeft(ctx context.Context, subject string) (int, error)
	// ReplaceRecoveryCodes replaces an account's recovery codes.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - at: when.
	//   - codes: the SHA-256 of each new code.
	//
	// Returns:
	//   - error: a failed statement.
	ReplaceRecoveryCodes(ctx context.Context, subject string, at time.Time, codes [][]byte) error
	// UseRecoveryCode uses up a recovery code.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - hash: the SHA-256 of the code.
	//
	// Returns:
	//   - bool: true when the code was unused.
	//   - error: a failed statement.
	UseRecoveryCode(ctx context.Context, subject string, hash []byte) (bool, error)
}

// Auditor records what happens to second factors. [store.Store] implements
// it.
type Auditor interface {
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

// Logger records what the service could not do.
type Logger interface {
	// Warn records a failure that gpsu works around.
	//
	// Parameters:
	//   - ctx: the request's context.
	//   - msg: the static message.
	//   - args: key-value pairs.
	Warn(ctx context.Context, msg string, args ...any)
}

// Config is what a [Service] needs.
type Config struct {
	// Store keeps the authenticator apps.
	Store Store

	// Codes keeps the recovery codes.
	Codes CodeStore

	// Passkeys keeps the passkeys.
	Passkeys PasskeyStore

	// Audit records each app added, each recovery code used, and each
	// removal.
	Audit Auditor

	// Keys encrypt the apps' secrets and the passkeys' credentials, or are
	// nil without a seal key.
	Keys *seal.Keyring

	// Site is the URL users reach gpsu at. Passkeys belong to its host. They
	// need a host name, not an IP address.
	Site *url.URL

	// Log records a failure to write the audit log.
	Log Logger

	// Now returns the current time.
	Now func() time.Time
}

// Service keeps the second factors of local accounts.
type Service struct {
	// relying runs the passkeys' WebAuthn ceremonies, or is nil when the
	// site's host cannot have passkeys.
	relying *webauthn.WebAuthn

	// cfg is what the service needs.
	cfg Config
}

// Enrollment is a new authenticator app's secret before it is confirmed.
type Enrollment struct {
	// Secret is the secret in base32 for typing into the app.
	Secret secret.Secret

	// URI is the key URI the app reads from a QR code. It holds the secret.
	URI secret.Secret
}

// Status is what second factors an account has.
type Status struct {
	// Added is when the app was added, or zero without one.
	Added time.Time

	// LastUsed is when the app's code was last used, or zero.
	LastUsed time.Time

	// RecoveryCodes counts the unused recovery codes.
	RecoveryCodes int

	// Passkeys counts the passkeys.
	Passkeys int

	// App reports a confirmed authenticator app.
	App bool
}

// Used says which second factor a code was.
type Used string

// Second factors a code can be.
const (
	// UsedApp is a code from the authenticator app.
	UsedApp Used = "app"

	// UsedRecoveryCode is a recovery code.
	UsedRecoveryCode Used = "recovery-code"
)

// Recovery codes and secrets.
const (
	// recoveryCodes is how many recovery codes an account gets.
	recoveryCodes = 10

	// codeHalf is the length of each half of a recovery code.
	codeHalf = 5

	// issuer names gpsu in authenticator apps and in passkeys.
	issuer = "gpsu"

	// sealLabel binds an app's encrypted secret to its account.
	sealLabel = "totp:"

	// reuseFor is how long Begin returns the same secret that waits.
	reuseFor = 10 * time.Minute
)

// Audit actions and log keys.
const (
	// actionAppAdded records a confirmed authenticator app.
	actionAppAdded = "authenticator-app-added"

	// actionCodesMade records new recovery codes.
	actionCodesMade = "recovery-codes-made"

	// actionCodeUsed records a recovery code used to sign in.
	actionCodeUsed = "recovery-code-used"

	// actionAppRemoved records an account's app removed.
	actionAppRemoved = "authenticator-app-removed"

	// actionRemoved records an account's second factors removed.
	actionRemoved = "second-factors-removed"

	// keyError is the log key of an error.
	keyError = "error"
)

// Errors.
var (
	// ErrCode reports a code that is wrong or was already used.
	ErrCode = errors.New("factors: the code is wrong or was already used")

	// ErrEnrolled reports a new app for an account that has one.
	ErrEnrolled = errors.New("factors: the account already has an authenticator app")

	// ErrNoFactor reports new recovery codes for an account without an app
	// or a passkey.
	ErrNoFactor = errors.New("factors: the account has no authenticator app or passkey")

	// ErrNoKey reports an app added without a seal key to encrypt its secret.
	ErrNoKey = errors.New("factors: an authenticator app needs a seal key")

	// ErrNotPending reports a confirmation without a new app waiting.
	ErrNotPending = errors.New("factors: no authenticator app waits to be confirmed")
)

// appCode is the shape of a code from the app: six digits.
var appCode = regexp.MustCompile(`^\d{6}$`)

// New returns a service.
//
// Parameters:
//   - cfg: what the service needs.
//
// Returns:
//   - *Service: the service.
func New(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	return &Service{relying: relyingPartyOf(cfg.Site), cfg: cfg}
}

// Available reports whether accounts can add an authenticator app. An app's
// secret needs the seal key.
//
// Returns:
//   - bool: true with a seal key.
func (s *Service) Available() bool {
	return s.cfg.Keys != nil
}

// Begin returns the secret of an app to add. A secret made in the last 10
// minutes that waits to be confirmed comes back. A reload or a mistyped code
// then keeps the app the user already scanned. Otherwise it makes a new
// secret in place of an older one.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - account: names the account in the app, such as its username.
//
// Returns:
//   - Enrollment: the secret and its key URI.
//   - error: [ErrNoKey], [ErrEnrolled], or a failed statement.
func (s *Service) Begin(ctx context.Context, subject, account string) (Enrollment, error) {
	if s.cfg.Keys == nil {
		return Enrollment{}, ErrNoKey
	}

	key, err := s.waiting(ctx, subject)
	if err != nil {
		return Enrollment{}, err
	}

	if key != "" {
		return Enrollment{Secret: key, URI: secret.Secret(totp.URI(key, issuer, account))}, nil
	}

	key = totp.NewSecret()

	sealed, keyID := s.cfg.Keys.Seal(key, sealLabel+subject)

	err = s.cfg.Store.PutPendingTOTP(ctx, &store.TOTPFactor{
		Created: s.cfg.Now(), Confirmed: time.Time{}, LastUsed: time.Time{}, Subject: subject, KeyID: keyID,
		SealedSecret: sealed, LastStep: 0,
	})
	if errors.Is(err, store.ErrConfirmed) {
		return Enrollment{}, ErrEnrolled
	}

	if err != nil {
		return Enrollment{}, wrap(err)
	}

	return Enrollment{Secret: key, URI: secret.Secret(totp.URI(key, issuer, account))}, nil
}

// Confirm adds the app that waits with a code from it. It makes the
// account's recovery codes.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - typed: a code from the app.
//
// Returns:
//   - []secret.Secret: the recovery codes. gpsu shows them once.
//   - error: [ErrNotPending], [ErrCode], or a failed query or statement.
func (s *Service) Confirm(ctx context.Context, subject, typed string) ([]secret.Secret, error) {
	factor, found, err := s.cfg.Store.TOTP(ctx, subject)
	if err != nil {
		return nil, wrap(err)
	}

	if !found || !factor.Confirmed.IsZero() {
		return nil, ErrNotPending
	}

	step, err := s.check(&factor, typed)
	if err != nil {
		return nil, err
	}

	codes, hashes := newRecoveryCodes()

	err = s.cfg.Store.ConfirmTOTP(ctx, subject, step, s.cfg.Now(), hashes)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrNotPending
	}

	if err != nil {
		return nil, wrap(err)
	}

	s.audit(ctx, subject, actionAppAdded, subject)

	return codes, nil
}

// NewRecoveryCodes replaces an account's recovery codes.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//
// Returns:
//   - []secret.Secret: the new codes. gpsu shows them once.
//   - error: [ErrNoFactor], or a failed query or statement.
func (s *Service) NewRecoveryCodes(ctx context.Context, subject string) ([]secret.Secret, error) {
	status, err := s.Status(ctx, subject)
	if err != nil {
		return nil, err
	}

	if !status.Enabled() {
		return nil, ErrNoFactor
	}

	codes, hashes := newRecoveryCodes()

	err = s.cfg.Codes.ReplaceRecoveryCodes(ctx, subject, s.cfg.Now(), hashes)
	if err != nil {
		return nil, wrap(err)
	}

	s.audit(ctx, subject, actionCodesMade, subject)

	return codes, nil
}

// Remove deletes an account's app, passkeys, and recovery codes.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who removes them.
//   - subject: the account's user.
//
// Returns:
//   - error: [store.ErrOwnerProtected] for the owner's factors removed by
//     someone else, or a failed statement.
func (s *Service) Remove(ctx context.Context, actor, subject string) error {
	err := s.cfg.Store.DeleteSecondFactors(ctx, actor, subject)
	if err != nil {
		return wrap(err)
	}

	s.audit(ctx, actor, actionRemoved, subject)

	return nil
}

// RemoveApp deletes an account's app. The recovery codes go too once the
// account has no passkey.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who removes it.
//   - subject: the account's user.
//
// Returns:
//   - error: a failed statement.
func (s *Service) RemoveApp(ctx context.Context, actor, subject string) error {
	err := s.cfg.Store.DeleteTOTP(ctx, subject)
	if err != nil {
		return wrap(err)
	}

	s.audit(ctx, actor, actionAppRemoved, subject)

	return nil
}

// Start encrypts each app's secret and each passkey's credential again under
// the current seal key. A key that was rotated then stops being needed.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: a secret that cannot be decrypted, or a failed query or
//     statement.
func (s *Service) Start(ctx context.Context) error {
	if s.cfg.Keys == nil {
		return nil
	}

	err := s.resealApps(ctx)
	if err != nil {
		return err
	}

	return s.resealPasskeys(ctx)
}

// Status says what second factors an account has.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//
// Returns:
//   - Status: the account's factors.
//   - error: a failed query.
func (s *Service) Status(ctx context.Context, subject string) (Status, error) {
	factor, found, err := s.cfg.Store.TOTP(ctx, subject)
	if err != nil {
		return Status{}, wrap(err)
	}

	passkeys, err := s.cfg.Passkeys.AccountPasskeys(ctx, subject)
	if err != nil {
		return Status{}, wrap(err)
	}

	status := Status{
		Added: time.Time{}, LastUsed: time.Time{}, RecoveryCodes: 0, Passkeys: len(passkeys),
		App: found && !factor.Confirmed.IsZero(),
	}

	if status.App {
		status.Added, status.LastUsed = factor.Confirmed, factor.LastUsed
	}

	status.RecoveryCodes, err = s.cfg.Codes.RecoveryCodesLeft(ctx, subject)
	if err != nil {
		return Status{}, wrap(err)
	}

	return status, nil
}

// Verify checks a second factor at sign-in. Six digits are a code from the
// app. Anything else is a recovery code. Each code works once.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - typed: the code as typed.
//
// Returns:
//   - Used: which factor the code was.
//   - error: [ErrCode], or a failed query or statement.
func (s *Service) Verify(ctx context.Context, subject, typed string) (Used, error) {
	typed = strings.TrimSpace(typed)

	if !appCode.MatchString(strings.ReplaceAll(typed, " ", "")) {
		used, err := s.cfg.Codes.UseRecoveryCode(ctx, subject, hashOf(typed))
		if err != nil {
			return "", wrap(err)
		}

		if !used {
			return "", ErrCode
		}

		s.audit(ctx, subject, actionCodeUsed, subject)

		return UsedRecoveryCode, nil
	}

	factor, found, err := s.cfg.Store.TOTP(ctx, subject)
	if err != nil {
		return "", wrap(err)
	}

	if !found || factor.Confirmed.IsZero() {
		return "", ErrCode
	}

	step, err := s.check(&factor, typed)
	if err != nil {
		return "", err
	}

	used, err := s.cfg.Store.UseTOTPStep(ctx, subject, step, s.cfg.Now())
	if err != nil {
		return "", wrap(err)
	}

	if !used {
		return "", ErrCode
	}

	return UsedApp, nil
}

// Enabled reports whether the account has a second factor: an app or a
// passkey.
//
// Returns:
//   - bool: true with either.
func (s *Status) Enabled() bool {
	return s.App || s.Passkeys > 0
}

// audit records an event. It logs a failure.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who acted.
//   - action: what they did.
//   - subject: the account it concerns.
func (s *Service) audit(ctx context.Context, actor, action, subject string) {
	err := s.cfg.Audit.Audit(ctx, store.Event{
		Time: s.cfg.Now(), ID: 0, Actor: actor, Action: action, Server: "", Detail: subject,
	})
	if err != nil {
		s.cfg.Log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}
}

// check matches a code against an app's secret. It refuses a step the app
// already used.
//
// Parameters:
//   - factor: the app.
//   - typed: the code as typed.
//
// Returns:
//   - uint64: the step the code matched.
//   - error: [ErrCode], or a secret that cannot be decrypted.
func (s *Service) check(factor *store.TOTPFactor, typed string) (uint64, error) {
	if s.cfg.Keys == nil {
		return 0, ErrNoKey
	}

	key, err := s.cfg.Keys.Open(factor.KeyID, factor.SealedSecret, sealLabel+factor.Subject)
	if err != nil {
		return 0, fmt.Errorf("factors: decrypt the authenticator app: %w", err)
	}

	step, ok, err := totp.Verify(key, typed, s.cfg.Now(), factor.LastStep)
	if err != nil {
		return 0, fmt.Errorf("factors: %w", err)
	}

	if !ok {
		return 0, ErrCode
	}

	return step, nil
}

// resealApps encrypts each app's secret again under the current seal key.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: a secret that cannot be decrypted, or a failed query or
//     statement.
func (s *Service) resealApps(ctx context.Context) error {
	factors, err := s.cfg.Store.TOTPFactors(ctx)
	if err != nil {
		return wrap(err)
	}

	for i := range factors {
		factor := &factors[i]
		if factor.KeyID == s.cfg.Keys.Current() {
			continue
		}

		key, err := s.cfg.Keys.Open(factor.KeyID, factor.SealedSecret, sealLabel+factor.Subject)
		if err != nil {
			return fmt.Errorf("factors: decrypt the authenticator app of %s: %w", factor.Subject, err)
		}

		sealed, keyID := s.cfg.Keys.Seal(key, sealLabel+factor.Subject)

		err = s.cfg.Store.ResealTOTP(ctx, factor.Subject, keyID, sealed)
		if err != nil {
			return wrap(err)
		}
	}

	return nil
}

// resealPasskeys encrypts each passkey's credential again under the current
// seal key.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: a credential that cannot be decrypted, or a failed query or
//     statement.
func (s *Service) resealPasskeys(ctx context.Context) error {
	passkeys, err := s.cfg.Passkeys.Passkeys(ctx)
	if err != nil {
		return wrap(err)
	}

	for i := range passkeys {
		passkey := &passkeys[i]
		if passkey.KeyID == s.cfg.Keys.Current() {
			continue
		}

		credential, err := s.openPasskey(passkey)
		if err != nil {
			return fmt.Errorf("%w of %s", err, passkey.Subject)
		}

		sealed, keyID := s.sealPasskey(passkey.Subject, &credential)

		err = s.cfg.Passkeys.ResealPasskey(ctx, passkey.ID, keyID, sealed, time.Time{})
		if err != nil {
			return wrap(err)
		}
	}

	return nil
}

// waiting returns the secret of an app that waits to be confirmed. It
// returns one made less than 10 minutes ago only.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//
// Returns:
//   - secret.Secret: the secret, or "" for none.
//   - error: a failed query, or a secret that does not decrypt.
func (s *Service) waiting(ctx context.Context, subject string) (secret.Secret, error) {
	factor, found, err := s.cfg.Store.TOTP(ctx, subject)
	if err != nil {
		return "", wrap(err)
	}

	if !found || !factor.Confirmed.IsZero() || s.cfg.Now().Sub(factor.Created) >= reuseFor {
		return "", nil
	}

	key, err := s.cfg.Keys.Open(factor.KeyID, factor.SealedSecret, sealLabel+subject)
	if err != nil {
		return "", fmt.Errorf("factors: decrypt the authenticator app: %w", err)
	}

	return key, nil
}

// hashOf returns the SHA-256 of a recovery code. Case, spaces, and dashes are
// ignored.
//
// Parameters:
//   - typed: the code as typed.
//
// Returns:
//   - []byte: the hash.
func hashOf(typed string) []byte {
	normalized := strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}

		return r
	}, strings.ToUpper(typed))

	sum := sha256.Sum256([]byte(normalized))

	return sum[:]
}

// newRecoveryCodes makes a set of recovery codes. Each has 50 random bits
// written as two groups of five base32 characters.
//
// Returns:
//   - []secret.Secret: the codes.
//   - [][]byte: the SHA-256 of each.
func newRecoveryCodes() ([]secret.Secret, [][]byte) {
	codes := make([]secret.Secret, 0, recoveryCodes)
	hashes := make([][]byte, 0, recoveryCodes)

	for range recoveryCodes {
		random := rand.Text()
		code := random[:codeHalf] + "-" + random[codeHalf:2*codeHalf]

		codes = append(codes, secret.Secret(code))
		hashes = append(hashes, hashOf(code))
	}

	return codes, hashes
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

	return fmt.Errorf("factors: %w", err)
}
