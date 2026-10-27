// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package accounts

import (
	"context"
	"errors"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/factors"
)

// Factors checks the second factors of local accounts. [factors.Service]
// implements it.
type Factors interface {
	// Available reports whether accounts can add an authenticator app.
	//
	// Returns:
	//   - bool: true with a seal key.
	Available() bool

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

// NextStep decides what a local sign-in needs after the password. An
// account with an app needs a code. An admin without one adds one first.
// Every account does when the sign-in limits require a second factor.
// Without a seal key, no account can add an app. Its sign-in then needs no
// second factor.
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

	switch {
	case status.App:
		return StepCode, nil
	case !s.factors.Available():
		return StepDone, nil
	default:
	}

	user, _, err := s.store.User(ctx, subject)
	if err != nil {
		return "", wrap(err)
	}

	limits, err := s.limits.Limits(ctx)
	if err != nil {
		return "", wrap(err)
	}

	if user.Role() == string(auth.RoleAdmin) || limits.RequireSecondFactor {
		return StepSetup, nil
	}

	return StepDone, nil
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
//   - error: [factors.ErrCode], a [*ThrottledError], [factors.ErrNoKey], or
//     a failed query or statement.
func (s *Service) VerifyCode(ctx context.Context, subject, typed string) (factors.Used, error) {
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
