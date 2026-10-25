// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestSignInPage covers the Sign-in page. Each client is a row followed by an
// empty one. The redirect URL is read-only. A new issuer's dialog sits inside
// the form. A removal's dialog posts on its own.
func TestSignInPage(t *testing.T) {
	t.Parallel()

	view := SignIn{
		CSRFToken: "token", Name: "Authentik", Issuer: "https://auth.example/", ClientID: "gpsu-web",
		RedirectURL: "https://gpsu.example/auth/callback", SecretHelp: "A secret is saved.",
		CLI: []CLIClient{{Issuer: "https://auth.example/cli/", ClientID: "gpsu-cli"}}, Enabled: true,
		Tabs: []Tab{{Label: "Sign-in", Href: "/settings/sign-in", Active: true}},
	}

	html := uitest.Render(t, SignInPage(view))
	for _, part := range []string{
		`action="/settings/sign-in"`, `value="https://gpsu.example/auth/callback" readonly`, "Current: Enabled",
		`aria-label="Issuer URL of client 2"`, `href="/settings/sign-in?confirm=remove"`,
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, "alertdialog")

	view.Confirm = ConfirmIssuer
	html = uitest.Render(t, SignInPage(view))
	assert.Less(t, strings.Index(html, `name="confirmIssuer"`), strings.Index(html, "</form>"),
		"the confirmation sends the page's form")

	view.Confirm, view.Enabled = ConfirmRemove, false
	html = uitest.Render(t, SignInPage(view))
	assert.Contains(t, html, `action="/settings/sign-in/remove"`)
	assert.Contains(t, html, "Add provider")
	assert.Contains(t, html, "Current: Disabled")
}
