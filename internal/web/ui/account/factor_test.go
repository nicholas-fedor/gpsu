// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestSecondFactorCard covers the card's three states. An account with an
// app sees its details and the two changes. One without sees the button
// that adds one. Without a seal key, the card says why it can't.
func TestSecondFactorCard(t *testing.T) {
	t.Parallel()

	view := testView()
	view.SecondFactor = &SecondFactor{
		Added: "10-21 08:40", LastUsed: "10-27 09:12", RecoveryCodes: "8", App: true, Available: true,
	}

	html := uitest.Render(t, Page(view))
	for _, part := range []string{
		"Current: Enabled", "Asked for after your password.", "added 10-21 08:40", "10-27 09:12", "8 left",
		"New recovery codes", "Remove app",
	} {
		assert.Contains(t, html, part)
	}

	view.SecondFactor = &SecondFactor{Added: "", LastUsed: "never", RecoveryCodes: "0", App: false, Available: true}
	html = uitest.Render(t, Page(view))
	assert.Contains(t, html, "Current: Disabled")
	assert.Contains(t, html, "Add authenticator app")

	view.SecondFactor.Available = false
	html = uitest.Render(t, Page(view))
	assert.Contains(t, html, "An authenticator app needs gpsu's seal key.")
	assert.NotContains(t, html, "Add authenticator app")
}

// TestFactorDialogs covers each dialog. The add dialog shows the key and
// asks for the password and a code. The codes dialog lists the codes once.
// The confirmations ask for a code and post to their change. Removal warns
// an account that must have an app. A refusal shows in its dialog.
func TestFactorDialogs(t *testing.T) {
	t.Parallel()

	view := testView()
	view.Dialog = &FactorDialog{
		Kind: DialogAddApp, URI: "otpauth://totp/gpsu:alex?secret=JBSWY3DPEHPK3PXP", Key: "JBSWY3DPEHPK3PXP",
		Error: "Current password is incorrect.", Codes: nil, Required: false,
	}

	html := uitest.Render(t, Page(view))
	for _, part := range []string{
		`role="dialog"`, "Set up an authenticator app", "JBSW Y3DP EHPK 3PXP", `name="current"`, `name="code"`,
		`action="/account/second-factor"`, "Current password is incorrect.", `href="/account"`,
	} {
		assert.Contains(t, html, part)
	}

	view.Dialog = &FactorDialog{Kind: DialogCodes, URI: "", Key: "", Error: "", Codes: []string{"K7QF2-MXR9W"}}
	html = uitest.Render(t, Page(view))
	assert.Contains(t, html, `role="alertdialog"`)
	assert.Contains(t, html, "<li>K7QF2-MXR9W</li>")

	view.Dialog = &FactorDialog{Kind: DialogNewCodes, URI: "", Key: "", Error: "", Codes: nil, Required: false}
	html = uitest.Render(t, Page(view))
	assert.Contains(t, html, `action="/account/second-factor/codes"`)
	assert.Contains(t, html, "Make new codes")

	view.Dialog = &FactorDialog{Kind: DialogRemoveApp, URI: "", Key: "", Error: "", Codes: nil, Required: true}
	html = uitest.Render(t, Page(view))
	assert.Contains(t, html, `action="/account/second-factor/remove"`)
	assert.Contains(t, html, "You'll add a new app at your next sign-in.")

	view.Dialog.Required = false
	assert.NotContains(t, uitest.Render(t, Page(view)), "next sign-in")
}
