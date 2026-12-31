// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
)

// LoginView is a login as its user or an admin sees it.
type LoginView struct {
	// Created is when it began.
	Created time.Time `json:"created"`

	// LastSeen is when it was last used.
	LastSeen time.Time `json:"lastSeen"`

	// Expires is when it ends.
	Expires time.Time `json:"expires"`

	// ID identifies it for revoking.
	ID string `json:"id"`

	// Kind is "browser" or "cli".
	Kind string `json:"kind"`

	// UserAgent is the client's User-Agent when it began.
	UserAgent string `json:"userAgent"`

	// Address is the client's address when it began.
	Address string `json:"address"`

	// Current reports the login this request came with.
	Current bool `json:"current"`
}

// UserChangeRequest is the body of a request to change a user. A field left
// out is left as it is.
type UserChangeRequest struct {
	// Role is "viewer", "operator", or "admin" to set the role in gpsu, or ""
	// to use the user's group role again.
	Role *auth.Role `json:"role"`

	// Disabled blocks or unblocks the user.
	Disabled *bool `json:"disabled"`
}

// TokenRequest is the body of a request to create a personal API token.
type TokenRequest struct {
	// Name is what the owner calls the token.
	Name string `json:"name"`

	// Duration is how long it lasts. An example is "720h". It is at most a
	// year.
	Duration string `json:"duration"`
}

// CreatedToken is a new token with its secret. It is shown only once.
type CreatedToken struct {
	// Secret is the whole token to send as a bearer token.
	Secret string `json:"secret"`

	// Token is the token.
	Token users.Token `json:"token"`
}

// me stands for the caller's own subject in a user's path.
const me = "me"

// Responses of user management.
var (
	// errUnknownUser is a user, login, or token that does not exist.
	errUnknownUser = fiber.NewError(fiber.StatusNotFound, "not found")

	// errLastAdmin is a change that would leave no enabled admin.
	errLastAdmin = fiber.NewError(fiber.StatusConflict, "the change would leave no enabled admin")

	// errOwnerProtected is a change to the owner's account by someone else.
	errOwnerProtected = fiber.NewError(fiber.StatusForbidden, "only the owner can change the owner's account")

	// errOwner is a change that would leave the owner unable to own gpsu.
	errOwner = fiber.NewError(fiber.StatusConflict,
		"transfer ownership before changing the owner's role or disabling them")

	// errNotOwner is a hand-over by someone who does not own gpsu.
	errNotOwner = fiber.NewError(fiber.StatusForbidden, "only the owner can transfer ownership")

	// errOwnerTarget is a user who may not own gpsu.
	errOwnerTarget = fiber.NewError(fiber.StatusBadRequest,
		"the new owner must be an enabled admin with a local password")

	// errBadUserChange is a user change that cannot be applied.
	errBadUserChange = fiber.NewError(fiber.StatusBadRequest,
		`the body must be {"role": "viewer", "operator", "admin", or "", "disabled": true or false}`)

	// errBadPreferences is a preferences body that cannot be read.
	errBadPreferences = fiber.NewError(fiber.StatusBadRequest, "the body must be preferences")

	// errBadTokenRequest is a token request that cannot be applied.
	errBadTokenRequest = fiber.NewError(fiber.StatusBadRequest,
		`the body must be {"name": 1 to 100 characters, "duration": up to "8784h"}`)
)

// changeUser applies an admin's change to a user. It ends the user's event
// streams so they reconnect under the change.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400, 404, or 409 for a change that fails.
func (s *API) changeUser(c fiber.Ctx) error {
	var request UserChangeRequest

	err := decodeStrict(c.Body(), &request)
	if err != nil || (request.Role == nil && request.Disabled == nil) {
		return errBadUserChange
	}

	subject := subjectOf(c)

	user, err := s.deps.Users.Change(c.Context(), authz.CallerOf(c).User.Subject, subject,
		users.Change{Role: request.Role, Disabled: request.Disabled})
	if err != nil {
		return userError(err, errBadUserChange)
	}

	s.deps.Live.Disconnect(subject)

	return c.JSON(user)
}

// createToken creates a personal API token for the caller when their role
// may.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400 for a request that cannot be applied, or a 403 for a role
//     that may not create tokens.
func (s *API) createToken(c fiber.Ctx) error {
	if !authz.CallerOf(c).Access.Can(access.CreateTokens) {
		return authz.ErrForbidden
	}

	var request TokenRequest

	err := decodeStrict(c.Body(), &request)
	if err != nil {
		return errBadTokenRequest
	}

	lifetime, err := time.ParseDuration(request.Duration)
	if err != nil {
		return errBadTokenRequest
	}

	token, secret, err := s.deps.Users.CreateToken(c.Context(), subjectOf(c), request.Name, lifetime)
	if err != nil {
		return userError(err, errBadTokenRequest)
	}

	return c.Status(fiber.StatusCreated).JSON(CreatedToken{Secret: secret, Token: token})
}

// deleteToken deletes one of a user's tokens.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a token that is not the user's.
func (s *API) deleteToken(c fiber.Ctx) error {
	err := s.deps.Users.DeleteToken(c.Context(), authz.CallerOf(c).User.Subject, subjectOf(c), c.Params("id"))
	if err != nil {
		return userError(err, errUnknownUser)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

// getUser serves a user.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a user that does not exist.
func (s *API) getUser(c fiber.Ctx) error {
	user, err := s.deps.Users.Get(c.Context(), subjectOf(c))
	if err != nil {
		return userError(err, errUnknownUser)
	}

	return c.JSON(user)
}

// listLogins serves a user's active logins.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query.
func (s *API) listLogins(c fiber.Ctx) error {
	logins, err := s.deps.Users.Logins(c.Context(), subjectOf(c))
	if err != nil {
		return fmt.Errorf("list logins: %w", err)
	}

	current := authz.CallerOf(c).LoginID
	views := make([]LoginView, 0, len(logins))

	for i := range logins {
		login := &logins[i]

		views = append(views, LoginView{
			Created: login.Created, LastSeen: login.LastSeen, Expires: login.Expires, ID: login.ID,
			Kind: login.Kind, UserAgent: login.UserAgent, Address: login.Address, Current: login.ID == current,
		})
	}

	return c.JSON(views)
}

// listTokens serves a user's personal API tokens without their secrets.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query.
func (s *API) listTokens(c fiber.Ctx) error {
	tokens, err := s.deps.Users.Tokens(c.Context(), subjectOf(c))
	if err != nil {
		return fmt.Errorf("list tokens: %w", err)
	}

	return c.JSON(tokens)
}

// listUsers serves every user.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query.
func (s *API) listUsers(c fiber.Ctx) error {
	listed, err := s.deps.Users.List(c.Context())
	if err != nil {
		return fmt.Errorf("list users: %w", err)
	}

	return c.JSON(listed)
}

// getPreferences serves the caller's preferences.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query.
func (s *API) getPreferences(c fiber.Ctx) error {
	preferences, err := s.deps.Users.Preferences(c.Context(), authz.CallerOf(c).User.Subject)
	if err != nil {
		return fmt.Errorf("read preferences: %w", err)
	}

	return c.JSON(preferences)
}

// putPreferences replaces the caller's preferences from the request body.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400 for preferences that cannot be applied, or a failed
//     statement.
func (s *API) putPreferences(c fiber.Ctx) error {
	var preferences users.Preferences

	err := decodeStrict(c.Body(), &preferences)
	if err != nil {
		return errBadPreferences
	}

	err = s.deps.Users.SavePreferences(c.Context(), authz.CallerOf(c).User.Subject, preferences)
	if errors.Is(err, users.ErrInvalid) {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}

	if err != nil {
		return fmt.Errorf("save preferences: %w", err)
	}

	return c.JSON(preferences)
}

// revokeLogin ends one of a user's logins. It also ends their event streams.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a login that is not the user's.
func (s *API) revokeLogin(c fiber.Ctx) error {
	subject := subjectOf(c)

	err := s.deps.Users.RevokeLogin(c.Context(), authz.CallerOf(c).User.Subject, subject, c.Params("id"))
	if err != nil {
		return userError(err, errUnknownUser)
	}

	s.deps.Live.Disconnect(subject)

	return c.SendStatus(fiber.StatusNoContent)
}

// self refuses a request about another user. An admin is refused too.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 for another user.
func (*API) self(c fiber.Ctx) error {
	if subjectOf(c) != authz.CallerOf(c).User.Subject {
		return authz.ErrForbidden
	}

	return c.Next()
}

// selfOrAdmin refuses a request about another user unless the caller is an
// admin.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 for another user.
func (*API) selfOrAdmin(c fiber.Ctx) error {
	caller := authz.CallerOf(c)
	if subjectOf(c) != caller.User.Subject && !caller.User.Role.Allows(auth.RoleAdmin) {
		return authz.ErrForbidden
	}

	return c.Next()
}

// signOutEverywhere ends every login and token of a user. It also ends their
// event streams.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a user that does not exist.
func (s *API) signOutEverywhere(c fiber.Ctx) error {
	subject := subjectOf(c)

	err := s.deps.Users.SignOutEverywhere(c.Context(), authz.CallerOf(c).User.Subject, subject)
	if err != nil {
		return userError(err, errUnknownUser)
	}

	s.deps.Live.Disconnect(subject)

	return c.SendStatus(fiber.StatusNoContent)
}

// transferOwner hands ownership of gpsu to the user. Only the owner may.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 for a caller who does not own gpsu, a 400 for a user who
//     may not own it, a 404 for an unknown user, or a failed statement.
func (s *API) transferOwner(c fiber.Ctx) error {
	err := s.deps.Users.TransferOwner(c.Context(), authz.CallerOf(c).User.Subject, subjectOf(c))
	if err != nil {
		return userError(err, errUnknownUser)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

// decodeStrict decodes a JSON body. It refuses unknown fields.
//
// Parameters:
//   - body: the body.
//   - value: where to decode it.
//
// Returns:
//   - error: a body that does not decode.
func decodeStrict(body []byte, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()

	err := decoder.Decode(value)
	if err != nil {
		return fmt.Errorf("decode body: %w", err)
	}

	return nil
}

// subjectOf returns the user a path names. "me" names the caller.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - string: the user's subject.
func subjectOf(c fiber.Ctx) string {
	subject := c.Params("subject")
	if subject == me {
		return authz.CallerOf(c).User.Subject
	}

	return subject
}

// userError maps a user management error to its response.
//
// Parameters:
//   - err: the error.
//   - invalid: the response for an invalid request.
//
// Returns:
//   - error: the response's error.
func userError(err, invalid error) error {
	switch {
	case errors.Is(err, users.ErrNotFound):
		return errUnknownUser
	case errors.Is(err, users.ErrLastAdmin):
		return errLastAdmin
	case errors.Is(err, store.ErrOwnerProtected):
		return errOwnerProtected
	case errors.Is(err, store.ErrOwner):
		return errOwner
	case errors.Is(err, store.ErrNotOwner):
		return errNotOwner
	case errors.Is(err, store.ErrOwnerTarget):
		return errOwnerTarget
	case errors.Is(err, users.ErrInvalid):
		return invalid
	default:
		return err
	}
}
