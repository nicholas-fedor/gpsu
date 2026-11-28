// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/util"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/browser"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/credentials"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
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

	// confirm names the change to confirm, such as "disable", or is "".
	confirm string
}

// Changes a user's page asks to confirm.
const (
	// confirmDisable confirms disabling the user.
	confirmDisable = "disable"

	// confirmRemoveFactors confirms removing the user's second factors.
	confirmRemoveFactors = "remove-factors"
)

// Refusals of a role the form cannot set.
var (
	// errBadRole refuses a role that doesn't exist.
	errBadRole = browser.Refuse(fiber.StatusBadRequest, "choose a role, or the group role", layout.NoticePage{
		Title:   "That role doesn't exist",
		Message: "gpsu didn't change the user. Choose a role or the group role, then save again.",
		Link:    "", LinkLabel: "Go back",
	})

	// errNoGroupRole refuses the group role to a local account. A local
	// account has no groups to take a role from.
	errNoGroupRole = browser.Refuse(fiber.StatusBadRequest, "choose a role. A local account has no group role",
		layout.NoticePage{
			Title: "Choose a role",
			Message: "gpsu didn't change the user. A local account has no group role to fall back to. " +
				"Choose a role and save again.",
			Link: "", LinkLabel: "Go back",
		})
)

// notices confirm each change after a user's page is drawn again.
var notices = map[string]string{
	"role":     "Role saved.",
	"disabled": "User disabled.",
	"enabled":  "User enabled.",
	"sign-out": "All logins and tokens revoked.",
	"login":    "Login revoked.",
	"token":    "Token revoked.",
	"owner":    "Ownership transferred.",
	"factors":  "Second factors removed.",
}

// ownerRefusals explain each refusal that protects the owner.
var ownerRefusals = []struct {
	// err is the refusal.
	err error

	// message explains it on the page.
	message string

	// status is the response's status code.
	status int
}{
	{
		err: users.ErrOwnerProtected, message: "Only the owner can change the owner's account.",
		status: fiber.StatusForbidden,
	},
	{
		err: accounts.ErrOwnerProtected, message: "Only the owner can change the owner's account.",
		status: fiber.StatusForbidden,
	},
	{
		err: users.ErrOwner, status: fiber.StatusConflict,
		message: "Not changed. Transfer ownership before you change the owner's role or disable them.",
	},
	{err: users.ErrNotOwner, message: "Only the owner can transfer ownership.", status: fiber.StatusForbidden},
	{
		err: users.ErrOwnerTarget, status: fiber.StatusBadRequest,
		message: "Not transferred. The new owner must be an enabled admin with a password set here.",
	},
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
			notice: "", err: "The user was not disabled. Type their name exactly to confirm.",
			confirm: confirmDisable, link: nil,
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

	shownTokens, tokenText, err := s.tokensOf(c, &user, &view, tokens)
	if err != nil {
		return err
	}

	kind, err := s.kindOf(c.Context(), subject)
	if err != nil {
		return err
	}

	role, roleTone := roleOf(user.Role)
	userStatus, statusTone := statusOf(&user, kind)
	group, _ := roleOf(user.GroupRole)

	page := usersUI.User{
		Confirm: disableConfirm(result.confirm, &user, len(logins), len(tokens), view.Caller.User.Name),
		Link:    result.link, SecondFactor: nil, ConfirmRemoveFactors: nil, Kind: kind,
		Account: accountOf(&user, kind), Base: Href(subject), Name: nameOf(&user), Email: user.Email,
		Subject: user.Subject, Role: role, Status: userStatus, GroupRole: group, Override: string(user.RoleOverride),
		FirstSeen: user.Created.In(view.Preferences.Location()).Format(time.DateOnly),
		LastSeen:  seen(user.LastSeen, &view.Preferences), TokenAccess: tokenText,
		Notice: result.notice, Error: result.err, CSRFToken: view.Shell.CSRFToken,
		Logins: credentials.Logins(logins, "", &view.Preferences, s.now()), Tokens: shownTokens,
		RoleTone: roleTone, StatusTone: statusTone, Disabled: user.Disabled, Owner: false, Self: false,
		Protected: false, CanTransfer: false, RequiresSecondFactor: false,
	}

	err = s.withOwnership(c, &page, &user, kind)
	if err != nil {
		return err
	}

	err = s.withSecondFactor(c, &page, &view, result.confirm)
	if err != nil {
		return err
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
	if handled, refused := s.refuseForOwner(c, subject, err); handled {
		return refused
	}

	if errors.Is(err, users.ErrLastAdmin) {
		return s.draw(c, subject, fiber.StatusConflict, &outcome{
			notice: "", err: "Not changed. At least one admin must stay enabled.", confirm: "", link: nil,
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
	if handled, refused := s.refuseForOwner(c, subject, err); handled {
		return refused
	}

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
	if handled, refused := s.refuseForOwner(c, subject, err); handled {
		return refused
	}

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
//   - error: a 400 for an unknown role or for the group role of a local
//     account, a 404 for an unknown user, or a failed statement.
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
		return errNoGroupRole
	}

	return s.change(c, subject, users.Change{Role: &role, Disabled: nil}, "role")
}

// show draws a user's page. ?confirm= reviews disabling them or removing
// their second factors. ?done= names a change just made.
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
		notice: notices[c.Query("done")], err: "", confirm: c.Query("confirm"), link: nil,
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
	if handled, refused := s.refuseForOwner(c, subject, err); handled {
		return refused
	}

	if err != nil {
		return userError(err, "sign out everywhere")
	}

	s.deps.Live.Disconnect(subject)

	return changed(c, subject, "sign-out")
}

// disableConfirm asks to confirm disabling a user when the page asked. A
// disabled user needs no confirmation.
//
// Parameters:
//   - confirm: the change the page asked to confirm, or "".
//   - user: the user.
//   - logins: how many logins they have.
//   - tokens: how many tokens they have.
//   - actor: the admin's name.
//
// Returns:
//   - *usersUI.Confirm: the confirmation, or nil.
func disableConfirm(confirm string, user *users.User, logins, tokens int, actor string) *usersUI.Confirm {
	if confirm != confirmDisable || user.Disabled {
		return nil
	}

	return &usersUI.Confirm{Effect: effectOf(logins, tokens), Actor: actor}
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
	return util.Counted(logins, "login") + " and " + util.Counted(tokens, "API token") +
		" stop working. Any open live view closes."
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

// refuseForOwner draws a user's page with why a change to the owner's
// account was refused.
//
// Parameters:
//   - c: the request.
//   - subject: the user.
//   - err: the change's failure, or nil.
//
// Returns:
//   - bool: true when err was a refusal that protects the owner.
//   - error: a failure to write the page.
func (s *Page) refuseForOwner(c fiber.Ctx, subject string, err error) (bool, error) {
	for _, refusal := range ownerRefusals {
		if errors.Is(err, refusal.err) {
			return true, s.draw(c, subject, refusal.status, &outcome{
				notice: "", err: refusal.message, confirm: "", link: nil,
			})
		}
	}

	return false, nil
}

// transferOwner hands ownership of gpsu to the user once the owner types
// their name. A name that does not match shows the page again.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for an unknown user, a failed statement, or a failure to
//     write.
func (s *Page) transferOwner(c fiber.Ctx) error {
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
			notice: "", err: "Not transferred. Type their name exactly to confirm.", confirm: "", link: nil,
		})
	}

	err = s.deps.Users.TransferOwner(c.Context(), authz.CallerOf(c).User.Subject, subject)
	if handled, refused := s.refuseForOwner(c, subject, err); handled {
		return refused
	}

	if err != nil {
		return userError(err, "transfer ownership")
	}

	return changed(c, subject, "owner")
}

// withOwnership says whether a user owns gpsu and what the admin may do
// about it.
//
// Parameters:
//   - c: the request.
//   - page: the user's page.
//   - user: the user.
//   - kind: where the user's sign-in comes from.
//
// Returns:
//   - error: a failed query.
func (s *Page) withOwnership(c fiber.Ctx, page *usersUI.User, user *users.User, kind string) error {
	owner, err := s.deps.Users.Owner(c.Context())
	if err != nil {
		return fmt.Errorf("read owner: %w", err)
	}

	viewer := authz.CallerOf(c).User.Subject

	page.Owner, page.Self = user.Owner, viewer == user.Subject
	page.Protected = user.Owner && !page.Self
	page.CanTransfer = owner == viewer && !page.Self && user.Role == auth.RoleAdmin && !user.Disabled &&
		kind == usersUI.KindPassword

	return nil
}

// tokensOf returns a user's tokens as the page shows them and what their
// tokens may do.
//
// Parameters:
//   - c: the request.
//   - user: the user.
//   - view: the page.
//   - tokens: the user's tokens.
//
// Returns:
//   - []ui.Token: the tokens.
//   - string: what their tokens may do.
//   - error: a failed query.
func (s *Page) tokensOf(
	c fiber.Ctx, user *users.User, view *frame.Page, tokens []users.Token,
) ([]ui.Token, string, error) {
	policy, err := s.deps.Access.Policy(c.Context(), user.Role)
	if err != nil {
		return nil, "", fmt.Errorf("read access: %w", err)
	}

	choices, err := s.deps.Defaults.Tokens(c.Context())
	if err != nil {
		return nil, "", fmt.Errorf("read token choices: %w", err)
	}

	return credentials.Tokens(tokens, &view.Preferences, s.now(), choices.Warning), tokenAccess(policy), nil
}
