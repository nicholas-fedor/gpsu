// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestSignInPage covers the Sign-in page. The sign-in limits card is its own
// form. Its blank fields show no placeholder. Each client is a row followed
// by an empty one. The redirect URL is read-only. A new issuer's dialog sits inside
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
	assert.NotContains(t, html, "Sign-in limits", "without limits there is no card")

	view.Limits = &SignInLimits{
		Sessions:            []TextField{{Key: "idleTimeout", Label: "Idle timeout", Value: "2h", Help: "Default: 12h."}},
		Failures:            []TextField{{Key: "failures", Label: "Failures before a wait", Value: "", Help: "Default: 5."}},
		RequireSecondFactor: true,
	}

	html = uitest.Render(t, SignInPage(view))
	for _, part := range []string{
		`action="/settings/sign-in/limits"`, `name="idleTimeout" value="2h"`, "Default: 12h.",
		`name="failures" value="" placeholder=""`, `name="requireSecondFactor" value="on" checked`,
	} {
		assert.Contains(t, html, part)
	}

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
