// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/credentials"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	usersUI "github.com/nicholas-fedor/gpsu/internal/web/ui/users"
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

// Users reads and changes users for an admin.
type Users interface {
	// Change sets a user's role in gpsu or disables them.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - subject: the user.
	//   - change: what changes.
	//
	// Returns:
	//   - users.User: the user after the change.
	//   - error: [users.ErrInvalid], [users.ErrNotFound],
	//     [users.ErrLastAdmin], or a failed statement.
	Change(ctx context.Context, actor, subject string, change users.Change) (users.User, error)

	// DeleteToken deletes one of a user's tokens.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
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

	// List returns every user.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - []users.User: the users.
	//   - error: a failed query.
	List(ctx context.Context) ([]users.User, error)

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
	//   - actor: the admin.
	//   - subject: the login's user.
	//   - id: the login.
	//
	// Returns:
	//   - error: [users.ErrNotFound], or a failed statement.
	RevokeLogin(ctx context.Context, actor, subject, id string) error

	// SignOutEverywhere ends every login and token a user has.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - subject: the user.
	//
	// Returns:
	//   - error: [users.ErrNotFound], or a failed statement.
	SignOutEverywhere(ctx context.Context, actor, subject string) error

	// Owner returns the subject of the user who owns gpsu.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - string: the owner's subject, or "" when gpsu has none.
	//   - error: a failed query.
	Owner(ctx context.Context) (string, error)

	// TransferOwner hands ownership of gpsu to another admin.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the owner.
	//   - subject: the new owner.
	//
	// Returns:
	//   - error: [users.ErrNotOwner], [users.ErrOwnerTarget], or a failed
	//     statement.
	TransferOwner(ctx context.Context, actor, subject string) error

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

// Access reads what each role may do now.
type Access interface {
	// Policy returns what a role may do now.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - role: the role.
	//
	// Returns:
	//   - access.Policy: the policy.
	//   - error: a failed query.
	Policy(ctx context.Context, role auth.Role) (access.Policy, error)
}

// Deps are what the pages draw from.
type Deps struct {
	// Frame builds the pages' shell.
	Frame *frame.Frame

	// Users reads and changes users.
	Users Users

	// Access reads what each role's tokens may do.
	Access Access

	// Defaults are the choices of an API token's lifetime.
	Defaults Defaults

	// Live ends a user's live streams when their access changes.
	Live *live.Hub

	// Accounts adds local accounts, or is nil without them.
	Accounts Accounts

	// Factors reads local accounts' second factors, or is nil without
	// local accounts.
	Factors Factors

	// PublicURL is the URL users reach gpsu at. Setup links start with it.
	PublicURL string
}

// Page serves the Users pages.
type Page struct {
	// deps are what the pages draw from.
	deps Deps
}

// filter is one tab that narrows the list.
type filter struct {
	// match reports a user the tab shows.
	match func(user *users.User) bool

	// key is the tab's ?filter= value, or "" for every user.
	key string

	// label names the tab.
	label string
}

// filters are the list's tabs in order.
var filters = []filter{
	{key: "", label: "All", match: func(*users.User) bool { return true }},
	{key: "admin", label: "Admins", match: roleIs(auth.RoleAdmin)},
	{key: "operator", label: "Operators", match: roleIs(auth.RoleOperator)},
	{key: "viewer", label: "Viewers", match: roleIs(auth.RoleViewer)},
	{key: "none", label: "No access", match: func(user *users.User) bool { return user.Role == "" && !user.Disabled }},
	{key: "disabled", label: "Disabled", match: func(user *users.User) bool { return user.Disabled }},
}

// New returns the Users pages.
//
// Parameters:
//   - deps: what they draw from.
//
// Returns:
//   - *Page: the pages.
func New(deps Deps) *Page {
	return &Page{deps: deps}
}

// Register installs the pages' routes. Only admins reach them.
//
// Parameters:
//   - router: where the routes go, behind the sign-in handlers.
func (s *Page) Register(router frame.Router) {
	admins := router.With(authz.RequireRole(auth.RoleAdmin))

	admins.Get("/users", s.list)
	admins.Get("/users/:subject", s.show)
	admins.Post("/users/:subject/role", s.setRole)
	admins.Post("/users/:subject/disable", s.disable)
	admins.Post("/users/:subject/enable", s.enable)
	admins.Post("/users/:subject/sign-out", s.signOutEverywhere)
	admins.Post("/users/:subject/logins/:id/revoke", s.revokeLogin)
	admins.Post("/users/:subject/tokens/:id/revoke", s.revokeToken)
	admins.Post("/users/:subject/owner", s.transferOwner)

	if s.deps.Accounts != nil {
		admins.Post("/users", s.add)
		admins.Post("/users/:subject/reset-link", s.resetLink)
	}

	if s.deps.Accounts != nil && s.deps.Factors != nil {
		admins.Post("/users/:subject/second-factor/remove", s.removeFactors)
	}
}

// drawList draws the Users page, with the add dialog or a setup link over it.
//
// Parameters:
//   - c: the request.
//   - status: the response's status.
//   - form: the add dialog, or nil.
//   - link: a new account's setup link, or nil.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) drawList(c fiber.Ctx, status int, form *usersUI.AddForm, link *usersUI.SetupLink) error {
	view, err := s.deps.Frame.Page(c, "Users", "users")
	if err != nil {
		return err
	}

	everyone, err := s.deps.Users.List(c.Context())
	if err != nil {
		return fmt.Errorf("list users: %w", err)
	}

	kinds, err := s.kinds(c.Context())
	if err != nil {
		return err
	}

	query, chosen := strings.TrimSpace(c.Query("q")), c.Query("filter")
	page := usersUI.List{
		Add: form, Link: link, Query: query, CSRFToken: view.Shell.CSRFToken,
		Filters: filtersOf(everyone, query, chosen), Rows: nil, CanAdd: s.deps.Accounts != nil,
	}

	for i := range everyone {
		user := &everyone[i]
		if !matches(user, query) || !shown(user, chosen) {
			continue
		}

		row, err := s.row(c.Context(), user, kindIn(kinds, user.Subject), &view.Preferences)
		if err != nil {
			return err
		}

		page.Rows = append(page.Rows, row)
	}

	c.Status(status)

	return frame.Render(c, view.Shell, usersUI.ListPage(page))
}

// list draws the Users page. ?q= searches names and email addresses. ?filter=
// picks a tab.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) list(c fiber.Ctx) error {
	var form *usersUI.AddForm

	if c.Query("add") != "" && s.deps.Accounts != nil {
		form = &usersUI.AddForm{Username: "", Name: "", Role: string(auth.RoleViewer), Error: ""}
	}

	return s.drawList(c, fiber.StatusOK, form, nil)
}

// row builds one user's row of the list.
//
// Parameters:
//   - ctx: cancellation.
//   - user: the user.
//   - kind: where their sign-in comes from.
//   - preferences: the admin's preferences.
//
// Returns:
//   - usersUI.Row: the row.
//   - error: a failed query.
func (s *Page) row(
	ctx context.Context, user *users.User, kind string, preferences *users.Preferences,
) (usersUI.Row, error) {
	logins, err := s.deps.Users.Logins(ctx, user.Subject)
	if err != nil {
		return usersUI.Row{}, fmt.Errorf("list logins: %w", err)
	}

	tokens, err := s.deps.Users.Tokens(ctx, user.Subject)
	if err != nil {
		return usersUI.Row{}, fmt.Errorf("list tokens: %w", err)
	}

	role, tone := roleOf(user.Role)
	status, statusTone := statusOf(user, kind)

	email := user.Email
	if kind != usersUI.KindProvider {
		email = "local account · " + accounts.Username(user.Subject)
	}

	lastSeen := seen(user.LastSeen, preferences)
	if kind == usersUI.KindPending {
		lastSeen = "never"
	}

	return usersUI.Row{
		Href: Href(user.Subject), Initials: initials(nameOf(user)), Name: nameOf(user), Email: email, Role: role,
		RoleNote: roleNote(user, kind), Status: status, LastSeen: lastSeen, RoleTone: tone,
		StatusTone: statusTone, Logins: len(logins), Tokens: len(tokens), Owner: user.Owner,
	}, nil
}

// Href returns the path of a user's page.
//
// Parameters:
//   - subject: the user.
//
// Returns:
//   - string: the path.
func Href(subject string) string {
	return "/users/" + url.PathEscape(subject)
}

// initials returns up to two initials of a name.
//
// Parameters:
//   - name: the name.
//
// Returns:
//   - string: the initials, such as "AK".
func initials(name string) string {
	var letters []rune

	for word := range strings.FieldsSeq(name) {
		first, _ := utf8.DecodeRuneInString(word)

		letters = append(letters, unicode.ToUpper(first))

		if len(letters) == 2 { //nolint:mnd // Two initials.
			break
		}
	}

	return string(letters)
}

// listHref returns the list's path with a search and a filter.
//
// Parameters:
//   - query: the search, or "".
//   - key: the filter, or "".
//
// Returns:
//   - string: the path.
func listHref(query, key string) string {
	values := url.Values{}
	if query != "" {
		values.Set("q", query)
	}

	if key != "" {
		values.Set("filter", key)
	}

	if len(values) == 0 {
		return "/users"
	}

	return "/users?" + values.Encode()
}

// matches reports a user whose name or email address holds a search.
//
// Parameters:
//   - user: the user.
//   - query: the search, or "" for every user.
//
// Returns:
//   - bool: true for a match.
func matches(user *users.User, query string) bool {
	query = strings.ToLower(query)

	return query == "" || strings.Contains(strings.ToLower(user.Name), query) ||
		strings.Contains(strings.ToLower(user.Email), query)
}

// nameOf returns a user's name. A user with none gets their subject.
//
// Parameters:
//   - user: the user.
//
// Returns:
//   - string: the name.
func nameOf(user *users.User) string {
	if user.Name == "" {
		return user.Subject
	}

	return user.Name
}

// roleIs returns a filter that matches the enabled users of a role.
//
// Parameters:
//   - role: the role.
//
// Returns:
//   - func(*users.User) bool: the filter.
func roleIs(role auth.Role) func(*users.User) bool {
	return func(user *users.User) bool { return user.Role == role && !user.Disabled }
}

// roleNote says where a user's role comes from.
//
// Parameters:
//   - user: the user.
//   - kind: where their sign-in comes from.
//
// Returns:
//   - string: the note.
func roleNote(user *users.User, kind string) string {
	switch {
	case kind == usersUI.KindPending || kind == usersUI.KindPassword:
		return "set in gpsu"
	case kind == usersUI.KindNone && user.RoleOverride == "":
		return "no account"
	case kind == usersUI.KindNone:
		return "set in gpsu"
	case user.RoleOverride != "":
		group, _ := roleOf(user.GroupRole)

		return "set in gpsu. Their groups say " + strings.ToLower(group)
	case user.Role == "":
		return "no mapped group"
	default:
		return "from groups"
	}
}

// roleOf names a role and the tone of its badge.
//
// Parameters:
//   - role: the role, or "" for none.
//
// Returns:
//   - string: the name, such as "Operator" or "No role".
//   - ui.Tone: the badge's tone.
func roleOf(role auth.Role) (string, ui.Tone) {
	switch role {
	case auth.RoleAdmin:
		return "Admin", ui.ToneInfo
	case auth.RoleOperator:
		return "Operator", ui.ToneInfo
	case auth.RoleViewer:
		return "Viewer", ui.ToneNormal
	default:
		return "No role", ui.ToneCritical
	}
}

// seen formats when a user was last seen.
//
// Parameters:
//   - at: when, or the zero time for never.
//   - preferences: the admin's preferences.
//
// Returns:
//   - string: the time, or "never".
func seen(at time.Time, preferences *users.Preferences) string {
	if at.IsZero() {
		return "never"
	}

	return credentials.Stamp(at, preferences)
}

// shown reports a user the chosen tab shows.
//
// Parameters:
//   - user: the user.
//   - key: the tab's key.
//
// Returns:
//   - bool: true when the tab shows them.
func shown(user *users.User, key string) bool {
	for _, tab := range filters {
		if tab.key == key {
			return tab.match(user)
		}
	}

	return true
}

// statusOf says whether a user may sign in and gives its tone.
//
// Parameters:
//   - user: the user.
//   - kind: where their sign-in comes from.
//
// Returns:
//   - string: "Active", "Setup pending", "No access", or "Disabled".
//   - ui.Tone: the status's tone.
func statusOf(user *users.User, kind string) (string, ui.Tone) {
	switch {
	case user.Disabled:
		return "Disabled", ui.ToneCritical
	case kind == usersUI.KindPending:
		return "Setup pending", ui.ToneNormal
	case user.Role == "":
		return "No access", ui.ToneWarn
	default:
		return "Active", ui.ToneNormal
	}
}

// kindIn returns a user's kind from a map of local accounts' kinds.
//
// Parameters:
//   - kinds: each local account's kind by subject.
//   - subject: the user.
//
// Returns:
//   - string: the user's kind. A local user missing from the map has no
//     account. Any other user signs in through the identity provider.
func kindIn(kinds map[string]string, subject string) string {
	if kind, ok := kinds[subject]; ok {
		return kind
	}

	if strings.HasPrefix(subject, auth.LocalPrefix) {
		return usersUI.KindNone
	}

	return usersUI.KindProvider
}

// filtersOf returns the list's tabs, each with how many users it shows.
//
// Parameters:
//   - everyone: every user.
//   - query: the search, which each tab keeps.
//   - chosen: the tab shown.
//
// Returns:
//   - []usersUI.Filter: the tabs.
func filtersOf(everyone []users.User, query, chosen string) []usersUI.Filter {
	tabs := make([]usersUI.Filter, 0, len(filters))

	for _, tab := range filters {
		count := 0

		for i := range everyone {
			if tab.match(&everyone[i]) {
				count++
			}
		}

		tabs = append(tabs, usersUI.Filter{
			Href: listHref(query, tab.key), Label: tab.label + " " + strconv.Itoa(count), Active: tab.key == chosen,
		})
	}

	return tabs
}
