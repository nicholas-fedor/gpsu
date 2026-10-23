// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package layout

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestSetup covers the page a setup link opens. It names the account and
// the password's minimum length. The form posts both passwords and the CSRF
// token to the link. A refusal is explained.
func TestSetup(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, Setup(&SetupPage{
		Action: "/auth/setup/K7Q2", Username: "riley", Expires: "2026-10-24 14:05", Error: "The passwords differ.",
		CSRFToken: "token", Version: "v0.4.0",
	}))

	for _, want := range []string{
		"<title>Set your password · gpsu</title>", "For riley on gpsu. At least 15 characters.",
		`action="/auth/setup/K7Q2"`, `name="_csrf" value="token"`, `name="password"`, `name="confirm"`,
		`autocomplete="new-password"`, `minlength="15"`, `role="alert"`, "The passwords differ.",
		"It expires at 2026-10-24 14:05.", "gpsu v0.4.0",
	} {
		assert.Contains(t, html, want)
	}
}

// TestSetupGone covers a link that no longer works. It says why and leads
// to sign in.
func TestSetupGone(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, SetupGone("v0.4.0"))
	assert.Contains(t, html, "This link no longer works")
	assert.Contains(t, html, "Ask an admin for a new one.")
	assert.Contains(t, html, `href="/auth/login"`)
}
