// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/credentials"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	usersUI "github.com/nicholas-fedor/gpsu/internal/web/ui/users"
)

// outcome is what a form changed. The page drawn after the form shows it.
type outcome struct {
	// link is a new setup link, shown once, or nil.
	link *usersUI.SetupLink

	// notice confirms a change, or is "".
	notice string

	// err explains a change that failed, or is "".
	err string

	// confirm asks to confirm disabling the user.
	confirm bool
}

// errBadRole refuses a role the form cannot set.
var errBadRole = fiber.NewError(fiber.StatusBadRequest, "choose a role, or the group role")

// notices confirm each change after a user's page is drawn again.
var notices = map[string]string{
	"role":     "Role saved.",
	"disabled": "The user was disabled.",
	"enabled":  "The user was enabled.",
	"sign-out": "Every login and token was ended.",
	"login":    "The login was revoked.",
	"token":    "The token was revoked.",
}

// changed redirects to a user's page after a change. The page then confirms it.
//
// Parameters:
//   - c: the request.
//   - subject: the user.
//   - done: the change, a key of notices.
//
// Returns:
//   - error: a failure to redirect.
func changed(c fiber.Ctx, subject, done string) error {
	return c.Redirect().Status(fiber.StatusSeeOther).To(Href(subject) + "?done=" + done)
}

// disable disables a user once the admin types their name. A name that does
// not match shows the review again.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for an unknown user, a failed statement, or a failure to
//     write.
func (s *Page) disable(c fiber.Ctx) error {
	subject, err := subjectParam(c)
	if err != nil {
		return err
	}

	user, err := s.deps.Users.Get(c.Context(), subject)
	if err != nil {
		return userError(err, "read user")
	}

	if strings.TrimSpace(c.FormValue("confirm")) != nameOf(&user) {
		return s.draw(c, subject, fiber.StatusBadRequest, &outcome{
			notice: "", err: "The user was not disabled. Type their name exactly to confirm.", confirm: true, link: nil,
		})
	}

	return s.change(c, subject, users.Change{Role: nil, Disabled: new(true)}, "disabled")
}

// draw writes a user's page.
//
// Parameters:
//   - c: the request.
//   - subject: the user.
//   - status: the response's status code.
//   - result: what a form changed.
//
// Returns:
//   - error: a 404 for an unknown user, a failed query, or a failure to
//     write.
func (s *Page) draw(c fiber.Ctx, subject string, status int, result *outcome) error {
	user, err := s.deps.Users.Get(c.Context(), subject)
	if err != nil {
		return userError(err, "read user")
	}

	view, err := s.deps.Frame.Page(c, nameOf(&user), "users")
	if err != nil {
		return err
	}

	logins, err := s.deps.Users.Logins(c.Context(), subject)
	if err != nil {
		return fmt.Errorf("list logins: %w", err)
	}

	tokens, err := s.deps.Users.Tokens(c.Context(), subject)
	if err != nil {
		return fmt.Errorf("list tokens: %w", err)
	}

	policy, err := s.deps.Access.Policy(c.Context(), user.Role)
	if err != nil {
		return fmt.Errorf("read access: %w", err)
	}

	choices, err := s.deps.Defaults.Tokens(c.Context())
	if err != nil {
		return fmt.Errorf("read token choices: %w", err)
	}

	kind, err := s.kindOf(c.Context(), subject)
	if err != nil {
		return err
	}

	role, roleTone := roleOf(user.Role)
	userStatus, statusTone := statusOf(&user, kind)
	group, _ := roleOf(user.GroupRole)
	page := usersUI.User{
		Confirm: nil, Link: result.link, Kind: kind, Account: accountOf(&user, kind), Base: Href(subject),
		Name: nameOf(&user), Email: user.Email, Subject: user.Subject, Role: role,
		Status: userStatus, GroupRole: group, Override: string(user.RoleOverride),
		FirstSeen: user.Created.In(view.Preferences.Location()).Format(time.DateOnly),
		LastSeen:  seen(user.LastSeen, &view.Preferences), TokenAccess: tokenAccess(policy),
		Notice: result.notice, Error: result.err, CSRFToken: view.Shell.CSRFToken,
		Logins:   credentials.Logins(logins, "", &view.Preferences, s.now()),
		Tokens:   credentials.Tokens(tokens, &view.Preferences, s.now(), choices.Warning),
		RoleTone: roleTone, StatusTone: statusTone,
		Disabled: user.Disabled,
	}

	if result.confirm && !user.Disabled {
		page.Confirm = &usersUI.Confirm{Effect: effectOf(len(logins), len(tokens)), Actor: view.Caller.User.Name}
	}

	c.Status(status)

	return frame.Render(c, view.Shell, usersUI.UserPage(page))
}

// enable lets a disabled user sign in again.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for an unknown user, or a failed statement.
func (s *Page) enable(c fiber.Ctx) error {
	subject, err := subjectParam(c)
	if err != nil {
		return err
	}

	return s.change(c, subject, users.Change{Role: nil, Disabled: new(false)}, "enabled")
}

// change applies a change to a user and ends their live streams. A change
// that would leave no enabled admin is explained on the page.
//
// Parameters:
//   - c: the request.
//   - subject: the user.
//   - change: what changes.
//   - done: the change's key of notices.
//
// Returns:
//   - error: a 404 for an unknown user, a failed statement, or a failure to
//     write.
func (s *Page) change(c fiber.Ctx, subject string, change users.Change, done string) error {
	_, err := s.deps.Users.Change(c.Context(), authz.CallerOf(c).User.Subject, subject, change)
	if errors.Is(err, users.ErrLastAdmin) {
		return s.draw(c, subject, fiber.StatusConflict, &outcome{
			notice: "", err: "Nothing changed. It would leave no enabled admin.", confirm: false, link: nil,
		})
	}

	if err != nil {
		return userError(err, "change user")
	}

	s.deps.Live.Disconnect(subject)

	return changed(c, subject, done)
}

// now returns the current time.
//
// Returns:
//   - [time.Time]: the time.
func (*Page) now() time.Time {
	return time.Now()
}

// revokeLogin ends one of a user's logins and their live streams.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a login that is not the user's, or a failed statement.
func (s *Page) revokeLogin(c fiber.Ctx) error {
	subject, err := subjectParam(c)
	if err != nil {
		return err
	}

	err = s.deps.Users.RevokeLogin(c.Context(), authz.CallerOf(c).User.Subject, subject, c.Params("id"))
	if err != nil {
		return userError(err, "revoke login")
	}

	s.deps.Live.Disconnect(subject)

	return changed(c, subject, "login")
}

// revokeToken deletes one of a user's tokens.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a token that is not the user's, or a failed statement.
func (s *Page) revokeToken(c fiber.Ctx) error {
	subject, err := subjectParam(c)
	if err != nil {
		return err
	}

	err = s.deps.Users.DeleteToken(c.Context(), authz.CallerOf(c).User.Subject, subject, c.Params("id"))
	if err != nil {
		return userError(err, "revoke token")
	}

	return changed(c, subject, "token")
}

// setRole sets a user's role in gpsu. It can also hand the role back to their
// groups.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400 for an unknown role, a 404 for an unknown user, or a
//     failed statement.
func (s *Page) setRole(c fiber.Ctx) error {
	subject, err := subjectParam(c)
	if err != nil {
		return err
	}

	role := auth.Role(c.FormValue("role"))
	if role != "" && !role.Valid() {
		return errBadRole
	}

	kind, err := s.kindOf(c.Context(), subject)
	if err != nil {
		return err
	}

	// A local account made here has no other role to fall back to.
	if role == "" && (kind == usersUI.KindPending || kind == usersUI.KindPassword) {
		return errBadRole
	}

	return s.change(c, subject, users.Change{Role: &role, Disabled: nil}, "role")
}

// show draws a user's page. ?confirm=disable reviews disabling them. ?done=
// names a change just made.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for an unknown user, a failed query, or a failure to
//     write.
func (s *Page) show(c fiber.Ctx) error {
	subject, err := subjectParam(c)
	if err != nil {
		return err
	}

	return s.draw(c, subject, fiber.StatusOK, &outcome{
		notice: notices[c.Query("done")], err: "", confirm: c.Query("confirm") == "disable", link: nil,
	})
}

// signOutEverywhere ends every login and token a user has.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for an unknown user, or a failed statement.
func (s *Page) signOutEverywhere(c fiber.Ctx) error {
	subject, err := subjectParam(c)
	if err != nil {
		return err
	}

	err = s.deps.Users.SignOutEverywhere(c.Context(), authz.CallerOf(c).User.Subject, subject)
	if err != nil {
		return userError(err, "sign out everywhere")
	}

	s.deps.Live.Disconnect(subject)

	return changed(c, subject, "sign-out")
}

// effectOf says what stops when a user is disabled.
//
// Parameters:
//   - logins: how many logins they have.
//   - tokens: how many tokens they have.
//
// Returns:
//   - string: the effect.
func effectOf(logins, tokens int) string {
	return counted(logins, "login") + " and " + counted(tokens, "API token") +
		" stop working. Any open live view closes."
}

// counted says how many of a thing there are. An example is "2 logins".
//
// Parameters:
//   - count: how many.
//   - thing: what, in the singular.
//
// Returns:
//   - string: the count and the thing.
func counted(count int, thing string) string {
	if count == 1 {
		return "1 " + thing
	}

	return strconv.Itoa(count) + " " + thing + "s"
}

// subjectParam returns the user a request names.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - string: the subject.
//   - error: a 404 for a name that cannot be read.
func subjectParam(c fiber.Ctx) (string, error) {
	subject, err := url.PathUnescape(c.Params("subject"))
	if err != nil || subject == "" {
		return "", fiber.ErrNotFound
	}

	return subject, nil
}

// tokenAccess says what a role's tokens may do.
//
// Parameters:
//   - policy: the role's policy.
//
// Returns:
//   - string: what the tokens may do.
func tokenAccess(policy access.Policy) string {
	if policy.TokenAccess == access.TokenRole {
		return "Their tokens act with their role"
	}

	return "Their tokens only read"
}

// userError maps a failure to change a user to its response.
//
// Parameters:
//   - err: the failure.
//   - action: what failed, for other failures.
//
// Returns:
//   - error: a 404 for an unknown user, login, or token, or err wrapped.
func userError(err error, action string) error {
	if errors.Is(err, users.ErrNotFound) {
		return fiber.ErrNotFound
	}

	return fmt.Errorf("%s: %w", action, err)
}
