// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"errors"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	accountUI "github.com/nicholas-fedor/gpsu/internal/web/ui/account"
)

// Token lifetimes.
const (
	// day is 24 hours.
	day = 24 * time.Hour

	// soon is how close to its end a token stands out.
	soon = 7 * day

	// dateLayout formats a token's dates.
	dateLayout = time.DateOnly

	// defaultLifetime is a new token's lifetime unless the user picks another.
	defaultLifetime = 90 * day
)

// lifetimes are the lifetimes a new token may have, from the shortest.
var lifetimes = []struct {
	// length is the lifetime.
	length time.Duration

	// label names it.
	label string
}{
	{7 * day, "7 days"}, {30 * day, "30 days"}, {90 * day, "90 days"}, {365 * day, "1 year"},
}

// errNoTokens refuses a token to a role that may not create one.
var errNoTokens = fiber.NewError(fiber.StatusForbidden, "your role may not create API tokens")

// createToken creates a personal API token and shows its secret once. A name
// or lifetime gpsu refuses is explained on the page.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 for a role that may not create tokens, a failed
//     statement, or a failure to write.
func (s *Page) createToken(c fiber.Ctx) error {
	caller := authz.CallerOf(c)
	if !caller.Access.Can(access.CreateTokens) {
		return errNoTokens
	}

	lifetime, err := time.ParseDuration(c.FormValue("lifetime"))
	if err != nil {
		lifetime = 0
	}

	token, secret, err := s.deps.Users.CreateToken(c.Context(), caller.User.Subject, c.FormValue("name"), lifetime)
	if errors.Is(err, users.ErrInvalid) {
		return s.draw(c, fiber.StatusBadRequest, &outcome{
			form: nil, created: nil, notice: "", err: "The token was not created. " + reasonOf(err),
		})
	}

	if err != nil {
		return fmt.Errorf("create token: %w", err)
	}

	return s.draw(c, fiber.StatusOK, &outcome{form: nil, created: &accountUI.Created{
		Name: token.Name, Access: accessLabel(caller.Access), Expires: token.Expires.Format(dateLayout), Secret: secret,
	}, notice: "", err: ""})
}

// revokeToken deletes one of the user's tokens.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a token that is not the user's, or a failed statement.
func (s *Page) revokeToken(c fiber.Ctx) error {
	subject := subjectOf(c)

	err := s.deps.Users.DeleteToken(c.Context(), subject, subject, c.Params("id"))
	if err != nil {
		return notFound(err, "revoke token")
	}

	return changed(c, "token")
}

// tokens lists the user's tokens for the page. A role that may not create
// tokens and has none sees no card.
//
// Parameters:
//   - c: the request.
//   - view: the page.
//
// Returns:
//   - *accountUI.Tokens: the card, or nil.
//   - error: a failed query.
func (s *Page) tokens(c fiber.Ctx, view *frame.Page) (*accountUI.Tokens, error) {
	stored, err := s.deps.Users.Tokens(c.Context(), view.Caller.User.Subject)
	if err != nil {
		return nil, fmt.Errorf("list tokens: %w", err)
	}

	allowed := view.Caller.Access.Can(access.CreateTokens)
	if !allowed && len(stored) == 0 {
		return nil, nil //nolint:nilnil // No card is not an error.
	}

	card := &accountUI.Tokens{
		Access: accessOf(view.Caller.Access), Lifetime: defaultLifetime.String(), List: nil, Lifetimes: nil,
		CanCreate: allowed,
	}

	for _, lifetime := range lifetimes {
		card.Lifetimes = append(card.Lifetimes, accountUI.Option{
			Value: lifetime.length.String(), Label: lifetime.label,
		})
	}

	now := s.now()

	for i := range stored {
		token := &stored[i]
		lastUsed := "never"

		if token.LastUsed != nil {
			lastUsed = stamp(*token.LastUsed, &view.Preferences)
		}

		card.List = append(card.List, accountUI.Token{
			ID: token.ID, Name: token.Name, LastUsed: lastUsed, Expires: token.Expires.Format(dateLayout),
			Soon: token.Expires.Sub(now) < soon,
		})
	}

	return card, nil
}

// accessLabel names what a role's tokens may do, for a token's details.
//
// Parameters:
//   - policy: the role's policy.
//
// Returns:
//   - string: "Read only" or "Your role".
func accessLabel(policy access.Policy) string {
	if policy.TokenAccess == access.TokenRole {
		return "Your role"
	}

	return "Read only"
}

// accessOf says what a role's tokens may do.
//
// Parameters:
//   - policy: the role's policy.
//
// Returns:
//   - string: "Tokens only read" or "Tokens act with your role".
func accessOf(policy access.Policy) string {
	if policy.TokenAccess == access.TokenRole {
		return "Tokens act with your role"
	}

	return "Tokens only read"
}
