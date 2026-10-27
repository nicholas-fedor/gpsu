// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package accounts

import (
	"context"
	"errors"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/factors"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// Factors checks the second factors of local accounts. [factors.Service]
// implements it.
type Factors interface {
	// Available reports whether accounts can add an authenticator app.
	//
	// Returns:
	//   - bool: true with a seal key.
	Available() bool

	// Confirm adds the app that waits with a code from it.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - typed: a code from the app.
	//
	// Returns:
	//   - []secret.Secret: the account's new recovery codes.
	//   - error: [factors.ErrCode], [factors.ErrNotPending], or a failed
	//     statement.
	Confirm(ctx context.Context, subject, typed string) ([]secret.Secret, error)

	// NewRecoveryCodes replaces an account's recovery codes.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//
	// Returns:
	//   - []secret.Secret: the new codes.
	//   - error: [factors.ErrNoFactor], or a failed query or statement.
	NewRecoveryCodes(ctx context.Context, subject string) ([]secret.Secret, error)

	// Remove deletes an account's app, passkeys, and recovery codes.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who removes them.
	//   - subject: the account's user.
	//
	// Returns:
	//   - error: a failed statement.
	Remove(ctx context.Context, actor, subject string) error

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
	RemoveApp(ctx context.Context, actor, subject string) error

	// Status returns what second factors an account has.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//
	// Returns:
	//   - factors.Status: the factors.
	//   - error: a failed query.
	Status(ctx context.Context, subject string) (factors.Status, error)

	// Verify checks a code from the app or a recovery code and uses it up.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - typed: the code as typed.
	//
	// Returns:
	//   - factors.Used: which factor the code was.
	//   - error: [factors.ErrCode], [factors.ErrNoKey], or a failed query or
	//     statement.
	Verify(ctx context.Context, subject, typed string) (factors.Used, error)
}

// Passkeys checks and changes the passkeys of local accounts.
// [factors.Service] implements it.
type Passkeys interface {
	// AddPasskey adds the passkey a registration made.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - name: what the user calls the passkey.
	//   - session: the ceremony's session.
	//   - response: the browser's registration response, as JSON.
	//
	// Returns:
	//   - []secret.Secret: new recovery codes, or nil.
	//   - error: [factors.ErrPasskeyName], [factors.ErrPasskey], or a failed
	//     query or statement.
	AddPasskey(ctx context.Context, subject, name string, session, response []byte) ([]secret.Secret, error)
	// FinishPasskeySignIn checks a sign-in with a passkey.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - session: the ceremony's session.
	//   - response: the browser's sign-in response, as JSON.
	//
	// Returns:
	//   - string: the passkey's account.
	//   - error: [factors.ErrNoPasskeys], [factors.ErrPasskey], or a failed
	//     query or statement.
	FinishPasskeySignIn(ctx context.Context, session, response []byte) (string, error)
	// FinishPasskeyStep checks a passkey used after the account's password.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - session: the ceremony's session.
	//   - response: the browser's sign-in response, as JSON.
	//
	// Returns:
	//   - error: [factors.ErrNoPasskeys], [factors.ErrPasskey], or a failed
	//     query or statement.
	FinishPasskeyStep(ctx context.Context, subject string, session, response []byte) error
	// RemovePasskey deletes one of an account's passkeys.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who removes it.
	//   - subject: the account's user.
	//   - id: the credential ID.
	//
	// Returns:
	//   - error: a not found error for a passkey the account lacks, or a
	//     failed statement.
	RemovePasskey(ctx context.Context, actor, subject string, id []byte) error
}

// Step is what a local sign-in still needs after the password.
type Step string

// Steps of a local sign-in.
const (
	// StepDone signs the user in.
	StepDone Step = "done"

	// StepCode asks for a code from the app or a recovery code.
	StepCode Step = "code"

	// StepSetup has the user add an authenticator app first.
	StepSetup Step = "setup"
)

// AddApp adds the authenticator app that waits on a user's own account. It
// checks the current password first, like a password change. A session
// left open therefore cannot add someone else's app.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//   - current: the current password.
//   - code: a code from the new app.
//
// Returns:
//   - []secret.Secret: the account's new recovery codes.
//   - error: [ErrNotManaged], [ErrCurrent], an [*ThrottledError],
//     [factors.ErrCode], [factors.ErrNotPending], or a failed query or
//     statement.
func (s *Service) AddApp(ctx context.Context, subject string, current secret.Secret, code string) (
	[]secret.Secret, error,
) {
	err := s.checkPassword(ctx, subject, current)
	if err != nil {
		return nil, err
	}

	codes, err := s.factors.Confirm(ctx, subject, code)
	if err != nil {
		return nil, wrap(err)
	}

	return codes, nil
}

// AddPasskey adds the passkey a registration made to a user's own account.
// It checks the current password first, like a password change.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//   - current: the current password.
//   - name: what the user calls the passkey.
//   - session: the ceremony's session.
//   - response: the browser's registration response, as JSON.
//
// Returns:
//   - []secret.Secret: new recovery codes, or nil when the account keeps
//     its own.
//   - error: [ErrNotManaged], [ErrCurrent], an [*ThrottledError],
//     [factors.ErrPasskeyName], [factors.ErrPasskey], or a failed query or
//     statement.
func (s *Service) AddPasskey(
	ctx context.Context, subject string, current secret.Secret, name string, session, response []byte,
) ([]secret.Secret, error) {
	if s.passkeys == nil {
		return nil, ErrNotManaged
	}

	err := s.checkPassword(ctx, subject, current)
	if err != nil {
		return nil, err
	}

	codes, err := s.passkeys.AddPasskey(ctx, subject, name, session, response)
	if err != nil {
		return nil, wrap(err)
	}

	return codes, nil
}

// FinishPasskeyStep checks a passkey used as the second step after the
// password. A right one clears the username's failures, like a right code.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - session: the ceremony's session.
//   - response: the browser's sign-in response, as JSON.
//
// Returns:
//   - error: [ErrNotManaged], [factors.ErrNoPasskeys], [factors.ErrPasskey],
//     or a failed query or statement.
func (s *Service) FinishPasskeyStep(ctx context.Context, subject string, session, response []byte) error {
	if s.passkeys == nil {
		return ErrNotManaged
	}

	err := s.passkeys.FinishPasskeyStep(ctx, subject, session, response)
	if err != nil {
		return wrap(err)
	}

	s.throttle.forget(Username(subject))

	return nil
}

// NewRecoveryCodes replaces a user's own recovery codes. It checks a code
// from the app or a recovery code first.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//   - code: a code from the app or a recovery code.
//
// Returns:
//   - []secret.Secret: the new codes.
//   - error: [ErrNotManaged], what [Service.VerifyCode] returns, or a failed
//     query or statement.
func (s *Service) NewRecoveryCodes(ctx context.Context, subject, code string) ([]secret.Secret, error) {
	_, err := s.VerifyCode(ctx, subject, code)
	if err != nil {
		return nil, err
	}

	codes, err := s.factors.NewRecoveryCodes(ctx, subject)
	if err != nil {
		return nil, wrap(err)
	}

	return codes, nil
}

// NextStep decides what a local sign-in needs after the password. An
// account with an app or a passkey needs a code or the passkey. An account that must have one and has
// none adds one first.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//
// Returns:
//   - Step: the step.
//   - error: a failed query.
func (s *Service) NextStep(ctx context.Context, subject string) (Step, error) {
	if s.factors == nil {
		return StepDone, nil
	}

	status, err := s.factors.Status(ctx, subject)
	if err != nil {
		return "", wrap(err)
	}

	if status.Enabled() {
		return StepCode, nil
	}

	required, err := s.RequiresSecondFactor(ctx, subject)
	if err != nil {
		return "", err
	}

	if required {
		return StepSetup, nil
	}

	return StepDone, nil
}

// RemoveApp removes a user's own authenticator app. Their recovery codes go
// too once they have no passkey. It checks a code from the app or a recovery
// code first.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//   - code: a code from the app or a recovery code.
//
// Returns:
//   - error: [ErrNotManaged], what [Service.VerifyCode] returns, or a failed
//     statement.
func (s *Service) RemoveApp(ctx context.Context, subject, code string) error {
	_, err := s.VerifyCode(ctx, subject, code)
	if err != nil {
		return err
	}

	return wrap(s.factors.RemoveApp(ctx, subject, subject))
}

// RemovePasskey removes one of a user's own passkeys. It checks a code from
// the app or a recovery code first.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//   - id: the passkey's credential ID.
//   - code: a code from the app or a recovery code.
//
// Returns:
//   - error: [ErrNotManaged], what [Service.VerifyCode] returns, a not
//     found error for a passkey the account lacks, or a failed statement.
func (s *Service) RemovePasskey(ctx context.Context, subject string, id []byte, code string) error {
	if s.passkeys == nil {
		return ErrNotManaged
	}

	_, err := s.VerifyCode(ctx, subject, code)
	if err != nil {
		return err
	}

	return wrap(s.passkeys.RemovePasskey(ctx, subject, subject, id))
}

// RemoveUserFactors removes another user's second factors: their app,
// passkeys, and recovery codes. An admin does it for a user who lost their
// devices. Only the owner can change the owner's account. A user removes
// their own with [Service.RemoveApp] and [Service.RemovePasskey], which ask
// for a code.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin's subject.
//   - subject: the account's user.
//
// Returns:
//   - error: [ErrNotManaged], [ErrOwnFactors], [ErrOwnerProtected], or a failed
//     query or statement.
func (s *Service) RemoveUserFactors(ctx context.Context, actor, subject string) error {
	if s.factors == nil {
		return ErrNotManaged
	}

	if actor == subject {
		return ErrOwnFactors
	}

	err := s.guardOwner(ctx, actor, subject)
	if err != nil {
		return err
	}

	return wrap(s.factors.Remove(ctx, actor, subject))
}

// RequiresSecondFactor reports whether an account must have a second factor:
// an app or a passkey. Admins must. Every account must when the sign-in
// limits say so. Without a seal key, no account must. None could add one.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//
// Returns:
//   - bool: true when it must.
//   - error: a failed query.
func (s *Service) RequiresSecondFactor(ctx context.Context, subject string) (bool, error) {
	if s.factors == nil || !s.factors.Available() {
		return false, nil
	}

	user, _, err := s.store.User(ctx, subject)
	if err != nil {
		return false, wrap(err)
	}

	limits, err := s.limits.Limits(ctx)
	if err != nil {
		return false, wrap(err)
	}

	return user.Role() == string(auth.RoleAdmin) || limits.RequireSecondFactor, nil
}

// SignInWithPasskey signs in with a passkey alone. The passkey's PIN or
// biometric makes it both factors. Its account must still have a password.
//
// Parameters:
//   - ctx: cancellation.
//   - session: the ceremony's session.
//   - response: the browser's sign-in response, as JSON.
//
// Returns:
//   - auth.Identity: the account's identity.
//   - error: [ErrNotManaged], [ErrRefused] for an account without a
//     password, [factors.ErrNoPasskeys], [factors.ErrPasskey], or a failed
//     query or statement.
func (s *Service) SignInWithPasskey(ctx context.Context, session, response []byte) (auth.Identity, error) {
	if s.passkeys == nil {
		return auth.Identity{}, ErrNotManaged
	}

	subject, err := s.passkeys.FinishPasskeySignIn(ctx, session, response)
	if err != nil {
		return auth.Identity{}, wrap(err)
	}

	name := Username(subject)

	identity, _, known, err := s.lookup(ctx, name)
	if err != nil {
		return auth.Identity{}, err
	}

	if !known {
		return auth.Identity{}, ErrRefused
	}

	s.throttle.forget(name)

	identity.IssuedAt = s.now()

	return identity, nil
}

// VerifyCode checks the second factor of a sign-in. Wrong codes slow the
// username down exactly like wrong passwords. Both count together.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - typed: a code from the app or a recovery code.
//
// Returns:
//   - factors.Used: which factor the code was.
//   - error: [ErrNotManaged] without second factors, [factors.ErrCode], a
//     [*ThrottledError], [factors.ErrNoKey], or a failed query or statement.
func (s *Service) VerifyCode(ctx context.Context, subject, typed string) (factors.Used, error) {
	if s.factors == nil {
		return "", ErrNotManaged
	}

	name := Username(subject)

	limits, err := s.limits.Limits(ctx)
	if err != nil {
		return "", wrap(err)
	}

	wait := s.throttle.wait(name, s.now(), &limits)
	if wait > 0 {
		return "", &ThrottledError{Wait: wait}
	}

	used, err := s.factors.Verify(ctx, subject, typed)
	if errors.Is(err, factors.ErrCode) {
		s.throttle.fail(name, s.now())

		return "", wrap(err)
	}

	if err != nil {
		return "", wrap(err)
	}

	s.throttle.forget(name)

	return used, nil
}

// checkPassword checks a user's current password before a change to their
// second factors. Wrong passwords count toward the username's throttle.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//   - current: the current password.
//
// Returns:
//   - error: [ErrNotManaged] without second factors, [ErrCurrent], an
//     [*ThrottledError], or a failed query.
func (s *Service) checkPassword(ctx context.Context, subject string, current secret.Secret) error {
	if s.factors == nil {
		return ErrNotManaged
	}

	_, err := s.SignIn(ctx, Username(subject), current)
	if errors.Is(err, ErrRefused) {
		return ErrCurrent
	}

	return err
}
