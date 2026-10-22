// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/nicholas-fedor/gpsu/internal/store"
)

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
//   - error: [ErrInvalid] for an unknown role. Otherwise [ErrNotFound],
//     [ErrLastAdmin], or a failed statement.
func (s *Service) Change(ctx context.Context, actor, subject string, change Change) (User, error) {
	storeChange := store.UserChange{RoleOverride: nil, Disabled: change.Disabled}

	var detail string

	if change.Role != nil {
		if *change.Role != "" && !change.Role.Valid() {
			return User{}, fmt.Errorf("%w: role %q", ErrInvalid, *change.Role)
		}

		role := string(*change.Role)

		storeChange.RoleOverride = &role

		detail += " role=" + role
	}

	if change.Disabled != nil {
		detail += " disabled=" + strconv.FormatBool(*change.Disabled)
	}

	stored, err := s.cfg.Store.ChangeUser(ctx, subject, storeChange)
	if err != nil {
		return User{}, mapStoreError(err)
	}

	s.audit(ctx, actor, actionUserChanged, subject, detail)

	return userOf(&stored), nil
}

// Logins returns a user's active logins.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//
// Returns:
//   - []store.Login: the logins, newest first.
//   - error: a failed query.
func (s *Service) Logins(ctx context.Context, subject string) ([]store.Login, error) {
	logins, err := s.cfg.Store.Logins(ctx, subject, s.cfg.Now())
	if err != nil {
		return nil, fmt.Errorf("users: %w", err)
	}

	return logins, nil
}

// RevokeLogin ends one of a user's logins.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who revokes it.
//   - subject: the login's user.
//   - id: the login.
//
// Returns:
//   - error: [ErrNotFound] for a login that is not the user's, or a failed
//     statement.
func (s *Service) RevokeLogin(ctx context.Context, actor, subject, id string) error {
	login, found, err := s.cfg.Store.Login(ctx, id)
	if err != nil {
		return fmt.Errorf("users: %w", err)
	}

	if !found || login.Subject != subject {
		return ErrNotFound
	}

	err = s.cfg.Store.RevokeLogin(ctx, id)
	if err != nil {
		return mapStoreError(err)
	}

	s.audit(ctx, actor, actionLoginRevoked, subject, login.Kind)

	return nil
}

// SignOutEverywhere ends every login and token of a user issued until now.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who signs them out.
//   - subject: the user.
//
// Returns:
//   - error: [ErrNotFound], or a failed statement.
func (s *Service) SignOutEverywhere(ctx context.Context, actor, subject string) error {
	err := s.cfg.Store.SignOutEverywhere(ctx, subject, s.cfg.Now())
	if err != nil {
		return mapStoreError(err)
	}

	s.audit(ctx, actor, actionSignedOut, subject, "")

	return nil
}

// mapStoreError maps the store's errors to the service's.
//
// Parameters:
//   - err: the store's error.
//
// Returns:
//   - error: [ErrNotFound], [ErrLastAdmin], or err wrapped.
func mapStoreError(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, store.ErrLastAdmin):
		return ErrLastAdmin
	default:
		return fmt.Errorf("users: %w", err)
	}
}
