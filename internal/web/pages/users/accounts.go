// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/factors"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	usersUI "github.com/nicholas-fedor/gpsu/internal/web/ui/users"
)

// Accounts adds local accounts and makes their setup links.
// [accounts.Service] implements it.
type Accounts interface {
	// Add adds a local account and returns its first setup link.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin's subject.
	//   - account: the account.
	//
	// Returns:
	//   - accounts.Link: the setup link.
	//   - error: [accounts.ErrUsername], [accounts.ErrTaken],
	//     [accounts.ErrRole], [accounts.ErrName], or a failed statement.
	Add(ctx context.Context, actor string, account accounts.NewAccount) (accounts.Link, error)

	// ResetLink makes a new setup link for a local account made here.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin's subject.
	//   - subject: the account's user.
	//
	// Returns:
	//   - accounts.Link: the link.
	//   - error: [accounts.ErrNotManaged], [store.ErrOwnerProtected], or a
	//     failed statement.
	ResetLink(ctx context.Context, actor, subject string) (accounts.Link, error)

	// Kind says where a user's sign-in comes from.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//
	// Returns:
	//   - accounts.Kind: where it comes from.
	//   - error: a failed query.
	Kind(ctx context.Context, subject string) (accounts.Kind, error)

	// Kinds says where each local account's sign-in comes from.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - map[string]accounts.Kind: each local account's kind by subject.
	//   - error: a failed query.
	Kinds(ctx context.Context) (map[string]accounts.Kind, error)

	// RemoveUserFactors removes another user's app, passkeys, and recovery
	// codes.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin's subject.
	//   - subject: the account's user.
	//
	// Returns:
	//   - error: [accounts.ErrOwnFactors], [store.ErrOwnerProtected], or a
	//     failed query or statement.
	RemoveUserFactors(ctx context.Context, actor, subject string) error

	// RequiresSecondFactor reports whether an account must have a second
	// factor.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//
	// Returns:
	//   - bool: true when it must.
	//   - error: a failed query.
	RequiresSecondFactor(ctx context.Context, subject string) (bool, error)
}

// Factors reads local accounts' second factors. [factors.Service]
// implements it.
type Factors interface {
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
}

// linkExpiry is how a setup link's expiry reads to the admin.
const linkExpiry = "2006-01-02 15:04"

// addRefusals explain each account the add form refuses.
var addRefusals = []struct {
	// err is the refusal.
	err error

	// message explains it.
	message string
}{
	{err: accounts.ErrUsername, message: "Use lowercase letters, digits, dots, dashes, and underscores."},
	{err: accounts.ErrTaken, message: "Another user has that username."},
	{err: accounts.ErrRole, message: "Choose viewer, operator, or admin."},
	{err: accounts.ErrName, message: "Use a name of at most 100 characters."},
}

// add adds a local account. Its setup link shows once over the list. A
// refused account draws the form again with the reason.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to draw the page.
func (s *Page) add(c fiber.Ctx) error {
	form := usersUI.AddForm{
		Username: strings.TrimSpace(c.FormValue("username")), Name: strings.TrimSpace(c.FormValue("name")),
		Role: c.FormValue("role"), Error: "",
	}

	link, err := s.deps.Accounts.Add(c.Context(), authz.CallerOf(c).User.Subject, accounts.NewAccount{
		Username: form.Username, Name: form.Name, Role: auth.Role(form.Role),
	})

	for _, refusal := range addRefusals {
		if errors.Is(err, refusal.err) {
			form.Error = refusal.message

			return s.drawList(c, fiber.StatusBadRequest, &form, nil)
		}
	}

	if err != nil {
		return fmt.Errorf("add an account: %w", err)
	}

	username := strings.ToLower(form.Username)
	name := form.Name

	if name == "" {
		name = username
	}

	role, _ := roleOf(auth.Role(form.Role))
	shown := s.linkOf(c, link, username, name, role)

	return s.drawList(c, fiber.StatusOK, nil, &shown)
}

// resetLink makes a new setup link for a local account made here. It shows
// once over the user's page.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for an unknown user, a failed statement, or a failure to
//     draw the page.
func (s *Page) resetLink(c fiber.Ctx) error {
	subject, err := subjectParam(c)
	if err != nil {
		return err
	}

	user, err := s.deps.Users.Get(c.Context(), subject)
	if err != nil {
		return userError(err, "read user")
	}

	link, err := s.deps.Accounts.ResetLink(c.Context(), authz.CallerOf(c).User.Subject, subject)
	if handled, refused := s.refuseForOwner(c, subject, err); handled {
		return refused
	}

	if errors.Is(err, accounts.ErrNotManaged) {
		return s.draw(c, subject, fiber.StatusBadRequest, &outcome{
			notice: "", err: "This user's password is not set here.", confirm: "", link: nil,
		})
	}

	if err != nil {
		return fmt.Errorf("make a reset link: %w", err)
	}

	role, _ := roleOf(user.Role)
	shown := s.linkOf(c, link, accounts.Username(subject), nameOf(&user), role)

	shown.Done = Href(subject)

	return s.draw(c, subject, fiber.StatusOK, &outcome{notice: "", err: "", confirm: "", link: &shown})
}

// kindOf says where a user's sign-in comes from. Without local accounts,
// every user signs in through the identity provider.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//
// Returns:
//   - string: the kind, as [usersUI.User.Kind] holds it.
//   - error: a failed query.
func (s *Page) kindOf(ctx context.Context, subject string) (string, error) {
	if s.deps.Accounts == nil {
		return usersUI.KindProvider, nil
	}

	kind, err := s.deps.Accounts.Kind(ctx, subject)
	if err != nil {
		return "", fmt.Errorf("read the account: %w", err)
	}

	return string(kind), nil
}

// kinds says where each local account's sign-in comes from.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - map[string]string: each local account's kind by subject. A missing
//     user signs in through the identity provider.
//   - error: a failed query.
func (s *Page) kinds(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}

	if s.deps.Accounts == nil {
		return out, nil
	}

	kinds, err := s.deps.Accounts.Kinds(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the accounts: %w", err)
	}

	for subject, kind := range kinds {
		out[subject] = string(kind)
	}

	return out, nil
}

// linkOf describes a setup link for the dialog that shows it once.
//
// Parameters:
//   - c: the request, for the admin's time zone.
//   - link: the link.
//   - username: the account's username.
//   - name: the account's display name.
//   - role: the account's role, as the dialog names it.
//
// Returns:
//   - usersUI.SetupLink: the link's dialog.
func (s *Page) linkOf(c fiber.Ctx, link accounts.Link, username, name, role string) usersUI.SetupLink {
	location := time.Local

	preferences, err := s.deps.Frame.Preferences(c.Context(), authz.CallerOf(c).User.Subject)
	if err == nil {
		location = preferences.Location()
	}

	return usersUI.SetupLink{
		URL:      link.URL(s.deps.PublicURL),
		Username: username, Name: name, Role: role, Expires: link.Expires.In(location).Format(linkExpiry),
		Done: "/users",
	}
}

// accountOf names a local account for its user's page.
//
// Parameters:
//   - user: the user.
//   - kind: where their sign-in comes from.
//
// Returns:
//   - string: the account, such as "Local account riley", or "".
func accountOf(user *users.User, kind string) string {
	if kind == usersUI.KindProvider {
		return ""
	}

	return "Local account " + accounts.Username(user.Subject)
}
