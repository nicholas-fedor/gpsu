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

// TestPasskeyForms covers the passkey forms of the sign-in pages. The
// sign-in page offers a passkey sign-in that keeps where to land. The code
// page offers the account's passkey and names it when there is no app. The
// setup page offers a passkey instead of an app.
func TestPasskeyForms(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, SignIn(&SignInPage{
		Error: "", Wait: "", Username: "", Next: "/audit", CSRFToken: "token", Provider: "", Version: "v0.4.0",
		SetupPending: false, Passkeys: true,
	}))
	for _, want := range []string{
		`action="/auth/passkey"`, `data-passkey="authenticate"`, `data-passkey-begin="/auth/passkey/begin"`,
		`name="next" value="/audit"`, "Sign in with a passkey", "passkeys.",
	} {
		assert.Contains(t, html, want)
	}

	html = uitest.Render(t, Code(&CodePage{
		Username: "nick", Error: "", Wait: "", App: false, Passkey: true, CSRFToken: "token", Version: "v0.4.0",
	}))
	assert.Contains(t, html, "Use your passkey to finish signing in as nick.")
	assert.Contains(t, html, `data-passkey-begin="/auth/verify/passkey/begin"`)
	assert.Contains(t, html, "Lost your passkey?")

	html = uitest.Render(t, Code(&CodePage{
		Username: "nick", Error: "", Wait: "", App: true, Passkey: false, CSRFToken: "token", Version: "v0.4.0",
	}))
	assert.NotContains(t, html, "Use a passkey")

	html = uitest.Render(t, AddApp(&AddAppPage{
		URI: "otpauth://totp/gpsu:nick?secret=JBSWY3DPEHPK3PXP", Key: "JBSWY3DPEHPK3PXP", Error: "",
		CSRFToken: "token", Version: "v0.4.0", Passkeys: true,
	}))
	assert.Contains(t, html, "<title>Add a second factor · gpsu</title>")
	assert.Contains(t, html, `data-passkey="register"`)
	assert.Contains(t, html, "Add a passkey instead")
}
