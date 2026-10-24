// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// testView returns an operator's page with one login and one token.
//
// Returns:
//   - View: the page.
func testView() View {
	return View{
		Name: "Alex Kim", Email: "alex@example.com", Role: "Operator", RoleTone: ui.ToneInfo,
		RoleFrom: "From your groups", CSRFToken: "token", AskAdmin: true,
		Preferences: Preferences{Mode: "dark", Temperature: "celsius", Clock: "24h", Live: true},
		Abilities: []Ability{
			{Label: "Chart temperatures, fans, and power", Note: "Up to 30 days back.", Granted: true},
			{Label: "See connection health", Note: "", Granted: false},
		},
		Logins: []ui.Login{{ID: "l1", Kind: "Browser", Client: "Firefox on Linux", Current: true}},
		Tokens: &Tokens{Access: "Read only", CanCreate: true, List: []ui.Token{{ID: "t1", Name: "cron"}}},
	}
}

// TestPage covers the My account page. The header names the user and their
// role and warns what signing out everywhere does. The abilities list what
// the role may do. An error and a notice show above the cards.
func TestPage(t *testing.T) {
	t.Parallel()

	view := testView()
	view.Error, view.Notice = "The theme must be system, light, or dark.", "Preferences saved."

	html := uitest.Render(t, Page(view))

	for _, part := range []string{
		"My account", "Alex Kim", "· alex@example.com", ">Operator<", "From your groups",
		`action="/account/sign-out"`, "Signs out every login and revokes every token. This session ends too.",
		`role="alert"`, "Preferences saved.", "Up to 30 days back.", "(not allowed)", "Need more? Ask an admin.",
		`id="preferences-title"`, `id="logins-title"`, `id="tokens-title"`,
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, "alertdialog", "no token was just created")
}

// TestPageBare covers an admin's page with no tokens card and no email.
func TestPageBare(t *testing.T) {
	t.Parallel()

	view := testView()
	view.Tokens, view.Email, view.AskAdmin = nil, "", false

	html := uitest.Render(t, Page(view))
	assert.NotContains(t, html, "tokens-title")
	assert.NotContains(t, html, " · ")
	assert.NotContains(t, html, "Ask an admin")
	assert.Equal(t, 1, strings.Count(html, `action="/account/sign-out"`))
}
