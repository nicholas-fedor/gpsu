// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package layout

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestSignIn covers the sign-in page with a provider. The form posts the
// username, password, CSRF token, and landing path. The provider's button
// keeps the landing path. The password field takes focus after a refusal.
func TestSignIn(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, SignIn(&SignInPage{
		Error: "Wrong username or password.", Wait: "", Username: "nick", Next: "/servers/r730xd?range=1h",
		CSRFToken: "token", Provider: "Authentik", Version: "v0.4.0",
	}))

	for _, want := range []string{
		"<title>Sign in · gpsu</title>", `action="/auth/login"`, `name="_csrf" value="token"`,
		`name="next" value="/servers/r730xd?range=1h"`, `name="username" value="nick"`,
		`autocomplete="current-password" autofocus`, `role="alert"`, "Wrong username or password.",
		`href="/auth/oidc?next=%2Fservers%2Fr730xd%3Frange%3D1h"`, "Sign in with Authentik", "gpsu login",
		"gpsu v0.4.0",
	} {
		assert.Contains(t, html, want)
	}
}

// TestSignInLocalOnly covers the page without a provider. It has no
// provider's button, and the username field takes focus. A throttled
// username sees how long to wait.
func TestSignInLocalOnly(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, SignIn(&SignInPage{
		Error: "", Wait: "2 minutes", Username: "", Next: "/", CSRFToken: "token", Provider: "", Version: "dev",
	}))

	assert.Contains(t, html, "Try again in 2 minutes.")
	assert.Contains(t, html, `autocomplete="username" autocapitalize="none" spellcheck="false" autofocus`)
	assert.NotContains(t, html, "/auth/oidc")
	assert.NotContains(t, html, "gpsu login")
	assert.Contains(t, html, "API token from My account")
}
