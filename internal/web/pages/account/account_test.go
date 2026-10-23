// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/theme"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/account/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	accountUI "github.com/nicholas-fedor/gpsu/internal/web/ui/account"
)

// fixture is the My account page behind a harness. Mocks stand in for what it
// consumes.
type fixture struct {
	// page signs requests in and holds the frame.
	page *pagetest.Harness

	// users is the account.
	users *mocks.MockUsers

	// boards is the dashboards.
	boards *mocks.MockDashboards

	// themes is the themes to pick from.
	themes *mocks.MockThemes
}

// builtinThemes returns themes that list gpsu's bundled themes with gpsu's
// own as the defaults.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *mocks.MockThemes: the themes.
func builtinThemes(t *testing.T) *mocks.MockThemes {
	t.Helper()

	builtins := theme.Builtins()

	entries := make([]theme.Entry, 0, len(builtins))
	for _, builtin := range builtins {
		entries = append(entries, theme.Entry{Resolved: theme.Resolved{}, Theme: builtin, Hash: "h", CSS: nil})
	}

	themes := mocks.NewMockThemes(t)
	themes.EXPECT().Catalog(mock.Anything).Return(entries, nil).Maybe()
	themes.EXPECT().Defaults(mock.Anything).Return(theme.DefaultChoice(), nil).Maybe()

	return themes
}

// choices returns the built-in API token choices.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *mocks.MockDefaults: the choices.
func choices(t *testing.T) *mocks.MockDefaults {
	t.Helper()

	choices := mocks.NewMockDefaults(t)
	choices.EXPECT().Tokens(mock.Anything).Return(defaults.Builtin(24*time.Hour).Tokens, nil).Maybe()

	return choices
}

// newFixture returns the page for a caller of a role. The user has one login
// from this browser and no tokens. They may start on one shared dashboard.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *fixture: the fixture.
func newFixture(t *testing.T, role auth.Role) *fixture {
	t.Helper()

	return newFixtureWith(t, role, nil)
}

// newFixtureWith returns the page for a caller of a role, with local
// accounts.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//   - local: the local accounts, or nil without them.
//
// Returns:
//   - *fixture: the fixture.
func newFixtureWith(t *testing.T, role auth.Role, local Accounts) *fixture {
	t.Helper()

	h := &fixture{
		page: pagetest.New(t, role), users: mocks.NewMockUsers(t), boards: mocks.NewMockDashboards(t),
		themes: builtinThemes(t),
	}
	subject := string(role)

	h.users.EXPECT().Get(mock.Anything, subject).Return(users.User{
		Subject: subject, Name: "Alex Kim", Email: "alex@example.com", Role: role, GroupRole: role,
	}, nil).Maybe()
	h.users.EXPECT().Logins(mock.Anything, subject).Return([]store.Login{{
		ID: "login", Kind: store.LoginBrowser, UserAgent: "Mozilla/5.0 (X11; Linux x86_64) Firefox/141.0",
		Address: "10.0.20.14", Created: time.Now().Add(-time.Hour), LastSeen: time.Now(),
	}}, nil).Maybe()
	h.users.EXPECT().Tokens(mock.Anything, subject).Return(nil, nil).Maybe()
	h.boards.EXPECT().List(mock.Anything, mock.Anything).Return([]dashboards.Dashboard{
		{ID: "fleet", Name: "Fleet", Shared: true},
	}, nil).Maybe()

	New(Deps{
		Frame: h.page.Frame, Users: h.users, Dashboards: h.boards, Themes: h.themes, Defaults: choices(t),
		Live: h.page.Hub, Accounts: local,
	}).Register(h.page.Router())

	return h
}

// TestShow covers the page for an operator. It names the user and their
// role and where it comes from. It lists what the role may do and the
// user's logins. An operator gets no tokens card by default.
func TestShow(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleOperator)

	reply := h.page.Get(t, "/account")
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"<title>My account · gpsu</title>", "Alex Kim", "alex@example.com", ">Operator<", "From your groups",
		"Up to 30 days back.", "Set and end overrides", "Firefox on Linux", "This browser", "Need more? Ask an admin.",
		`<option value="fleet">Fleet</option>`, `<option value="7d">7 days</option>`,
	} {
		assert.Contains(t, reply.Body, part)
	}

	assert.NotContains(t, reply.Body, `<option value="1y">`, "an operator may not chart a year")
	assert.NotContains(t, reply.Body, "tokens-title")
}

// TestShowNotices covers the confirmation of a change after the page is
// drawn again. An unknown change confirms nothing.
func TestShowNotices(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleViewer)

	for done, notice := range notices {
		assert.Contains(t, h.page.Get(t, "/account?done="+done).Body, notice)
	}

	assert.NotContains(t, h.page.Get(t, "/account?done=bogus").Body, `role="status"`)
}

// TestShowFailures covers each read that fails. The page is not drawn.
func TestShowFailures(t *testing.T) {
	t.Parallel()

	for name, fail := range map[string]func(h *fixture){
		"user": func(h *fixture) {
			h.users.EXPECT().Get(mock.Anything, "viewer").Return(users.User{}, errors.New("gone"))
		},
		"logins": func(h *fixture) {
			h.users.EXPECT().Get(mock.Anything, "viewer").Return(users.User{Name: "Sam"}, nil)
			h.users.EXPECT().Logins(mock.Anything, "viewer").Return(nil, errors.New("gone"))
		},
		"dashboards": func(h *fixture) {
			h.users.EXPECT().Get(mock.Anything, "viewer").Return(users.User{Name: "Sam"}, nil)
			h.users.EXPECT().Logins(mock.Anything, "viewer").Return(nil, nil)
			h.boards.EXPECT().List(mock.Anything, mock.Anything).Return(nil, errors.New("gone"))
		},
		"themes": func(h *fixture) {
			h.users.EXPECT().Get(mock.Anything, "viewer").Return(users.User{Name: "Sam"}, nil)
			h.users.EXPECT().Logins(mock.Anything, "viewer").Return(nil, nil)
			h.boards.EXPECT().List(mock.Anything, mock.Anything).Return(nil, nil)
			h.themes.EXPECT().Catalog(mock.Anything).Return(nil, errors.New("gone"))
		},
		"default themes": func(h *fixture) {
			h.users.EXPECT().Get(mock.Anything, "viewer").Return(users.User{Name: "Sam"}, nil)
			h.users.EXPECT().Logins(mock.Anything, "viewer").Return(nil, nil)
			h.boards.EXPECT().List(mock.Anything, mock.Anything).Return(nil, nil)
			h.themes.EXPECT().Catalog(mock.Anything).Return(nil, nil)
			h.themes.EXPECT().Defaults(mock.Anything).Return(theme.Choice{}, errors.New("gone"))
		},
		"tokens": func(h *fixture) {
			h.users.EXPECT().Get(mock.Anything, "viewer").Return(users.User{Name: "Sam"}, nil)
			h.users.EXPECT().Logins(mock.Anything, "viewer").Return(nil, nil)
			h.boards.EXPECT().List(mock.Anything, mock.Anything).Return(nil, nil)
			h.users.EXPECT().Tokens(mock.Anything, "viewer").Return(nil, errors.New("gone"))
		},
	} {
		h := &fixture{
			page: pagetest.New(t, auth.RoleViewer), users: mocks.NewMockUsers(t), boards: mocks.NewMockDashboards(t),
			themes: mocks.NewMockThemes(t),
		}
		fail(h)
		h.themes.EXPECT().Catalog(mock.Anything).Return(nil, nil).Maybe()
		h.themes.EXPECT().Defaults(mock.Anything).Return(theme.DefaultChoice(), nil).Maybe()
		New(Deps{
			Frame: h.page.Frame, Users: h.users, Dashboards: h.boards, Themes: h.themes, Defaults: choices(t),
			Live: h.page.Hub,
		}).Register(h.page.Router())

		assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/account").Status, name)
	}
}

// TestTokenChoicesFail covers token choices that cannot be read. A user
// with a token gets no page.
func TestTokenChoicesFail(t *testing.T) {
	t.Parallel()

	h := &fixture{
		page: pagetest.New(t, auth.RoleViewer), users: mocks.NewMockUsers(t), boards: mocks.NewMockDashboards(t),
		themes: builtinThemes(t),
	}
	h.users.EXPECT().Get(mock.Anything, "viewer").Return(users.User{Name: "Sam"}, nil)
	h.users.EXPECT().Logins(mock.Anything, "viewer").Return(nil, nil)
	h.boards.EXPECT().List(mock.Anything, mock.Anything).Return(nil, nil)
	h.users.EXPECT().Tokens(mock.Anything, "viewer").Return([]users.Token{{ID: "A", Name: "cron"}}, nil)

	failing := mocks.NewMockDefaults(t)
	failing.EXPECT().Tokens(mock.Anything).Return(defaults.Tokens{}, errors.New("gone"))
	New(Deps{
		Frame: h.page.Frame, Users: h.users, Dashboards: h.boards, Themes: h.themes, Defaults: failing,
		Live: h.page.Hub,
	}).Register(h.page.Router())

	assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/account").Status)
}

// TestAbilitiesOf covers what a page says a role may do. A viewer charts up
// to a day back and may not set overrides. An admin charts everything with
// no limit to note.
func TestAbilitiesOf(t *testing.T) {
	t.Parallel()

	viewer := abilitiesOf(access.DefaultPolicy(auth.RoleViewer))
	require.Len(t, viewer, len(access.Capabilities())+1)

	for _, ability := range viewer {
		if ability.Label == access.ChartReadings.Label() {
			assert.Equal(t, "Up to 24 hours back.", ability.Note)
		}
	}

	assert.False(t, viewer[len(viewer)-1].Granted, "viewers may not set overrides")

	for _, ability := range abilitiesOf(access.DefaultPolicy(auth.RoleAdmin)) {
		assert.True(t, ability.Granted, ability.Label)
		assert.Empty(t, ability.Note, ability.Label)
	}
}

// TestHelpers covers role names and where a role comes from. Refusals read
// as sentences. A missing login or token is not found.
func TestHelpers(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "Operator", roleName(auth.RoleOperator))
	assert.Empty(t, roleName(""))
	assert.Equal(t, "Set by an admin", roleFrom(&users.User{RoleOverride: auth.RoleAdmin}, nil))
	assert.Equal(t, "From your groups", roleFrom(&users.User{}, nil))
	assert.Equal(t, "From the configuration file", roleFrom(&users.User{}, &accountUI.Password{Configured: true}))

	assert.Equal(t, "The clock must be 24h or 12h.",
		reasonOf(fmt.Errorf("%w: the clock must be 24h or 12h", users.ErrInvalid)))
	assert.Empty(t, reasonOf(errors.New("")))

	require.ErrorIs(t, notFound(users.ErrNotFound, "revoke"), fiber.ErrNotFound)
	require.ErrorContains(t, notFound(errors.New("gone"), "revoke"), "revoke: gone")
}
