// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/theme"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/credentials"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	accountUI "github.com/nicholas-fedor/gpsu/internal/web/ui/account"
)

// Defaults are the choices of an API token's lifetime.
type Defaults interface {
	// Tokens returns the API token choices that apply now.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - defaults.Tokens: the choices.
	//   - error: a failed query.
	Tokens(ctx context.Context) (defaults.Tokens, error)
}

// Users reads and changes the signed-in user's account.
type Users interface {
	// CreateToken creates a personal API token.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the token's owner.
	//   - name: what the owner calls it.
	//   - lifetime: how long it lasts.
	//
	// Returns:
	//   - users.Token: the token.
	//   - string: its secret, shown only now.
	//   - error: [users.ErrInvalid] for a bad name or lifetime, or a failed
	//     statement.
	CreateToken(ctx context.Context, subject, name string, lifetime time.Duration) (users.Token, string, error)

	// DeleteToken deletes one of a user's tokens.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who deletes it.
	//   - subject: the token's owner.
	//   - id: the token.
	//
	// Returns:
	//   - error: [users.ErrNotFound], or a failed statement.
	DeleteToken(ctx context.Context, actor, subject, id string) error

	// Get returns a user.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//
	// Returns:
	//   - users.User: the user.
	//   - error: [users.ErrNotFound], or a failed query.
	Get(ctx context.Context, subject string) (users.User, error)

	// Logins returns a user's active logins.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//
	// Returns:
	//   - []store.Login: the logins, newest first.
	//   - error: a failed query.
	Logins(ctx context.Context, subject string) ([]store.Login, error)

	// RevokeLogin ends one of a user's logins.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who ends it.
	//   - subject: the login's user.
	//   - id: the login.
	//
	// Returns:
	//   - error: [users.ErrNotFound], or a failed statement.
	RevokeLogin(ctx context.Context, actor, subject, id string) error

	// SavePreferences stores a user's preferences.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//   - preferences: the preferences.
	//
	// Returns:
	//   - error: [users.ErrInvalid] for preferences gpsu cannot apply, or a
	//     failed statement.
	SavePreferences(ctx context.Context, subject string, preferences users.Preferences) error

	// SignOutEverywhere ends every login and token a user has.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who signs them out.
	//   - subject: the user.
	//
	// Returns:
	//   - error: [users.ErrNotFound], or a failed statement.
	SignOutEverywhere(ctx context.Context, actor, subject string) error

	// Tokens returns a user's personal API tokens.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//
	// Returns:
	//   - []users.Token: the tokens, newest first.
	//   - error: a failed query.
	Tokens(ctx context.Context, subject string) ([]users.Token, error)
}

// Dashboards lists the dashboards a user may start on.
type Dashboards interface {
	// List returns the dashboards the caller may see.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - caller: the user.
	//
	// Returns:
	//   - []dashboards.Dashboard: the dashboards.
	//   - error: a failed query.
	List(ctx context.Context, caller dashboards.Caller) ([]dashboards.Dashboard, error)
}

// Themes lists the themes a user may pick.
type Themes interface {
	// Catalog returns every theme.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - []theme.Entry: the themes.
	//   - error: a failed query.
	Catalog(ctx context.Context) ([]theme.Entry, error)

	// Defaults returns the site's default themes.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - theme.Choice: the defaults.
	//   - error: a failed query.
	Defaults(ctx context.Context) (theme.Choice, error)
}

// Deps are what the page draws from.
type Deps struct {
	// Frame builds the page's shell.
	Frame *frame.Frame

	// Users reads and changes the account.
	Users Users

	// Dashboards lists the dashboards to start on.
	Dashboards Dashboards

	// Themes lists the themes to pick from.
	Themes Themes

	// Defaults are the choices of an API token's lifetime.
	Defaults Defaults

	// Live ends a user's live streams when their logins end.
	Live *live.Hub

	// Accounts changes local accounts' passwords, or is nil without them.
	Accounts Accounts

	// Factors reads local accounts' second factors, or is nil without
	// local accounts.
	Factors Factors
}

// Page serves the My account page and its forms.
type Page struct {
	// deps are what the page draws from.
	deps Deps
}

// outcome is what a form changed. The page drawn after the form shows it.
type outcome struct {
	// form is the preferences form as sent, or nil to show the saved ones.
	form *users.Preferences

	// created is a token just created, or nil.
	created *accountUI.Created

	// dialog changes the second factor over the page, or is nil.
	dialog *accountUI.FactorDialog

	// notice confirms a change, or is "".
	notice string

	// err explains a change that failed, or is "".
	err string
}

// notices confirm each change after the page is drawn again.
var notices = map[string]string{
	"preferences":     "Preferences saved.",
	"login":           "Login revoked.",
	"token":           "Token revoked.",
	"password":        "Password changed. Your other logins were signed out.",
	"app-removed":     "Authenticator app removed.",
	"passkey-added":   "Passkey added.",
	"passkey-renamed": "Passkey renamed.",
	"passkey-removed": "Passkey removed.",
}

// New returns the My account page.
//
// Parameters:
//   - deps: what it draws from.
//
// Returns:
//   - *Page: the page.
func New(deps Deps) *Page {
	return &Page{deps: deps}
}

// Register installs the page's routes.
//
// Parameters:
//   - router: where the routes go, behind the sign-in handlers.
func (s *Page) Register(router frame.Router) {
	router.Get("/account", s.show)
	router.Post("/account/preferences", s.savePreferences)
	router.Post("/account/logins/:id/revoke", s.revokeLogin)
	router.Post("/account/sign-out", s.signOutEverywhere)
	router.Post("/account/tokens", s.createToken)
	router.Post("/account/tokens/:id/revoke", s.revokeToken)

	if s.deps.Accounts != nil {
		router.Post("/account/password", s.changePassword)
	}

	if s.deps.Accounts != nil && s.deps.Factors != nil {
		router.Post("/account/second-factor", s.addApp)
		router.Post("/account/second-factor/codes", s.newCodes)
		router.Post("/account/second-factor/remove", s.removeApp)
		router.Post("/account/passkeys/begin", s.beginPasskey)
		router.Post("/account/passkeys", s.addPasskey)
		router.Post("/account/passkeys/:id/rename", s.renamePasskey)
		router.Post("/account/passkeys/:id/remove", s.removePasskey)
	}
}

// draw writes the page after a form or on its own.
//
// Parameters:
//   - c: the request.
//   - status: the response's status code.
//   - result: what a form changed.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) draw(c fiber.Ctx, status int, result *outcome) error {
	view, err := s.deps.Frame.Page(c, "My account", "account")
	if err != nil {
		return err
	}

	subject := view.Caller.User.Subject

	user, err := s.deps.Users.Get(c.Context(), subject)
	if err != nil {
		return fmt.Errorf("read user: %w", err)
	}

	logins, err := s.deps.Users.Logins(c.Context(), subject)
	if err != nil {
		return fmt.Errorf("list logins: %w", err)
	}

	form := view.Preferences
	if result.form != nil {
		form = *result.form
	}

	preferences, err := s.preferencesForm(c, &view, &form)
	if err != nil {
		return err
	}

	tokens, err := s.tokens(c, &view)
	if err != nil {
		return err
	}

	changes, err := s.changesPassword(c.Context(), subject)
	if err != nil {
		return err
	}

	card, err := s.secondFactor(c.Context(), subject, &view.Preferences)
	if err != nil {
		return err
	}

	dialog, err := s.openDialog(c, subject, card, result.dialog)
	if err != nil {
		return err
	}

	page := accountUI.View{
		Tokens: tokens, Created: result.created, SecondFactor: card, Dialog: dialog, ChangesPassword: changes,
		Name: user.Name, Email: user.Email,
		Role: roleName(user.Role), RoleFrom: roleFrom(&user), Notice: result.notice, Error: result.err,
		CSRFToken:   view.Shell.CSRFToken,
		Preferences: preferences, Abilities: abilitiesOf(view.Caller.Access),
		Logins:   credentials.Logins(logins, view.Caller.LoginID, &view.Preferences, s.now()),
		RoleTone: ui.ToneInfo, AskAdmin: user.Role != auth.RoleAdmin,
	}

	c.Status(status)

	return frame.Render(c, view.Shell, accountUI.Page(page))
}

// now returns the current time.
//
// Returns:
//   - [time.Time]: the time.
func (*Page) now() time.Time {
	return time.Now()
}

// show draws the page. ?done= names a change just made. The page confirms
// it. ?dialog= opens a dialog of the second factor over the page.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) show(c fiber.Ctx) error {
	var dialog *accountUI.FactorDialog

	if kind := c.Query("dialog"); kind != "" && kind != accountUI.DialogCodes {
		dialog = dialogOf(kind)
	}

	if id := c.Query("passkey"); dialog != nil && id != "" {
		dialog.Passkey = &accountUI.PasskeyRow{ID: id, Name: "", Added: "", LastUsed: ""}
	}

	if dialog != nil {
		c.Set(fiber.HeaderCacheControl, "no-store")
	}

	return s.draw(c, fiber.StatusOK, &outcome{
		form: nil, created: nil, dialog: dialog, notice: notices[c.Query("done")], err: "",
	})
}

// abilitiesOf lists what a role may and may not do.
//
// Parameters:
//   - policy: the role's policy.
//
// Returns:
//   - []accountUI.Ability: every capability, and setting overrides.
func abilitiesOf(policy access.Policy) []accountUI.Ability {
	abilities := make([]accountUI.Ability, 0, len(access.Capabilities())+1)

	for _, capability := range access.Capabilities() {
		ability := accountUI.Ability{Label: capability.Label(), Note: "", Granted: policy.Can(capability)}
		if capability == access.ChartReadings && ability.Granted && policy.LongestRange != access.RangeAll {
			ability.Note = "Up to " + policy.LongestRange.Label() + " back."
		}

		abilities = append(abilities, ability)
	}

	overrides := policy.Role == auth.RoleOperator || policy.Role == auth.RoleAdmin

	return append(abilities, accountUI.Ability{Label: "Set and end overrides", Note: "", Granted: overrides})
}

// changed redirects to the page after a change. The page then confirms it.
//
// Parameters:
//   - c: the request.
//   - done: the change, a key of notices.
//
// Returns:
//   - error: a failure to redirect.
func changed(c fiber.Ctx, done string) error {
	return c.Redirect().Status(fiber.StatusSeeOther).To("/account?done=" + done)
}

// notFound maps a missing login or token to a 404.
//
// Parameters:
//   - err: the failure.
//   - action: what failed, for other failures.
//
// Returns:
//   - error: the response's error.
func notFound(err error, action string) error {
	if errors.Is(err, users.ErrNotFound) {
		return fiber.ErrNotFound
	}

	return fmt.Errorf("%s: %w", action, err)
}

// reasonOf turns a refusal from the users service into a sentence for the
// page.
//
// Parameters:
//   - err: the refusal, which wraps [users.ErrInvalid].
//
// Returns:
//   - string: the reason, such as "The clock must be 24h or 12h."
func reasonOf(err error) string {
	reason := strings.TrimPrefix(err.Error(), users.ErrInvalid.Error()+": ")
	if reason == "" {
		return ""
	}

	return strings.ToUpper(reason[:1]) + reason[1:] + "."
}

// roleFrom says where a user's role comes from.
//
// Parameters:
//   - user: the user.
//
// Returns:
//   - string: the source.
func roleFrom(user *users.User) string {
	if user.RoleOverride != "" {
		return "Set in gpsu"
	}

	return "From your groups"
}

// roleName names a role for a badge. An example is "Operator".
//
// Parameters:
//   - role: the role.
//
// Returns:
//   - string: the name.
func roleName(role auth.Role) string {
	if role == "" {
		return ""
	}

	return strings.ToUpper(string(role[:1])) + string(role[1:])
}

// subjectOf returns the signed-in user's subject.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - string: the subject.
func subjectOf(c fiber.Ctx) string {
	return authz.CallerOf(c).User.Subject
}
