// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package layout

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestCode covers the page that asks for a code. It names the account. Its
// form posts the code and the CSRF token. A refusal and a wait are
// explained. It offers recovery codes.
func TestCode(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, Code(&CodePage{
		Username: "nick", Error: "That code is wrong.", Wait: "30 seconds", CSRFToken: "token", Version: "v0.4.0",
	}))

	for _, want := range []string{
		"<title>Enter your code · gpsu</title>", "finish signing in as nick.", `action="/auth/verify"`,
		`name="_csrf" value="token"`, `name="code"`, `autocomplete="one-time-code"`, "That code is wrong.",
		"Try again in 30 seconds.", "Enter a recovery code instead.", "gpsu v0.4.0",
	} {
		assert.Contains(t, html, want)
	}
}

// TestAddApp covers the page that adds an authenticator app. It shows the
// key as a QR code and as text. Its form posts the app's first code.
func TestAddApp(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, AddApp(&AddAppPage{
		URI: "otpauth://totp/gpsu:nick?secret=JBSWY3DPEHPK3PXP", Key: "JBSWY3DPEHPK3PXP", Error: "",
		CSRFToken: "token", Version: "v0.4.0",
	}))

	for _, want := range []string{
		"<title>Set up an authenticator app · gpsu</title>", `aria-label="QR code of your authenticator app&#39;s key"`,
		"JBSW Y3DP EHPK 3PXP", `action="/auth/second-factor"`, `inputmode="numeric"`, "Add app",
	} {
		assert.Contains(t, html, want)
	}

	assert.NotContains(t, html, `role="alert"`)
}

// TestSaveCodes covers the page that shows new recovery codes. It lists
// each code. Continuing posts to finish the sign-in.
func TestSaveCodes(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, SaveCodes(&SaveCodesPage{
		Codes: []string{"K7QF2-MXR9W", "A2Z6M-HJ7KD"}, CSRFToken: "token", Version: "v0.4.0",
	}))

	for _, want := range []string{
		"<title>Save your recovery codes · gpsu</title>", "<li>K7QF2-MXR9W</li>", "gpsu won't show them again.",
		`action="/auth/second-factor/done"`, `name="_csrf" value="token"`,
	} {
		assert.Contains(t, html, want)
	}
}
