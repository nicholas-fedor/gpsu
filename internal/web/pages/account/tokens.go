// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"errors"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/browser"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/credentials"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	accountUI "github.com/nicholas-fedor/gpsu/internal/web/ui/account"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// errNoTokens refuses a token to a role that may not create one.
var errNoTokens = browser.Refuse(fiber.StatusForbidden, "your role may not create API tokens", layout.NoticePage{
	Title: "Your role can't create API tokens", Message: "Ask an admin for a role that may create them.",
	Link: "/account", LinkLabel: "Go to My account",
})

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
			form: nil, created: nil, dialog: nil, notice: "",
			err: "The token was not created. " + refusal.Sentence(err),
		})
	}

	if err != nil {
		return fmt.Errorf("create token: %w", err)
	}

	return s.draw(c, fiber.StatusOK, &outcome{form: nil, created: &accountUI.Created{
		Name: token.Name, Access: accessLabel(caller.Access), Expires: token.Expires.Format(credentials.DateLayout),
		Secret: secret,
	}, dialog: nil, notice: "", err: ""})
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

	choices, err := s.deps.Defaults.Tokens(c.Context())
	if err != nil {
		return nil, fmt.Errorf("read token choices: %w", err)
	}

	card := &accountUI.Tokens{
		Access: accessOf(view.Caller.Access), Lifetime: choices.Start.String(),
		List:      credentials.Tokens(stored, &view.Preferences, s.now(), choices.Warning),
		Lifetimes: make([]accountUI.Option, 0, len(choices.Lifetimes)), CanCreate: allowed,
	}

	for _, lifetime := range choices.Lifetimes {
		card.Lifetimes = append(card.Lifetimes, accountUI.Option{
			Value: lifetime.String(), Label: defaults.Label(lifetime),
		})
	}

	return card, nil
}

// accessLabel names what a role's tokens may do. A token's details show it.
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
//   - string: "Read only" or "Same access as your role".
func accessOf(policy access.Policy) string {
	if policy.TokenAccess == access.TokenRole {
		return "Same access as your role"
	}

	return "Read only"
}
