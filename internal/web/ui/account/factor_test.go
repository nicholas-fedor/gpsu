// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestSecondFactorCard covers the card's three states. An account with an
// app sees its details and the two changes. One without sees the button
// that adds one. Without a seal key, the card says why it can't.
func TestSecondFactorCard(t *testing.T) {
	t.Parallel()

	view := testView()
	view.SecondFactor = &SecondFactor{
		Summary: ui.SecondFactor{
			Added: "10-21 08:40", LastUsed: "10-27 09:12", RecoveryCodes: "8", App: true, Enabled: true,
		},
		Available: true,
	}

	html := uitest.Render(t, Page(view))
	for _, part := range []string{
		"Current: Enabled", "Asked for after your password.", "added 10-21 08:40", "10-27 09:12", "8 left",
		"New recovery codes", "Remove app",
	} {
		assert.Contains(t, html, part)
	}

	view.SecondFactor = &SecondFactor{
		Summary:   ui.SecondFactor{Added: "", LastUsed: "never", RecoveryCodes: "0", App: false},
		Available: true,
	}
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
	assert.Contains(t, html, "You'll add a new app or passkey at your next sign-in.")

	view.Dialog.Required = false
	assert.NotContains(t, uitest.Render(t, Page(view)), "next sign-in")
}

// TestPasskeysCard covers the Passkeys card. Each passkey shows with its
// links. An unused one says so. Without passkeys there is an empty state.
// A browser without WebAuthn hides the button that adds one. Without a host
// name the card says why passkeys are missing.
func TestPasskeysCard(t *testing.T) {
	t.Parallel()

	view := testView()
	view.SecondFactor = &SecondFactor{
		Passkeys: []PasskeyRow{
			{ID: "YQ", Name: "Laptop", Added: "10-21 08:40", LastUsed: "10-27 10:41"},
			{ID: "Yg", Name: "Phone", Added: "10-24 09:00", LastUsed: ""},
		},
		Summary: ui.SecondFactor{Enabled: true}, Available: true, PasskeysAvailable: true,
	}

	html := uitest.Render(t, Page(view))
	for _, part := range []string{
		"Laptop", "used 10-27 10:41", "never used", `href="/account?dialog=rename-passkey&amp;passkey=YQ"`,
		`href="/account?dialog=remove-passkey&amp;passkey=Yg"`, `data-passkey-needs`, "Add passkey",
	} {
		assert.Contains(t, html, part)
	}

	view.SecondFactor.Passkeys = nil
	assert.Contains(t, uitest.Render(t, Page(view)), "No passkeys yet.")

	view.SecondFactor.PasskeysAvailable = false
	html = uitest.Render(t, Page(view))
	assert.Contains(t, html, "Passkeys need gpsu's public URL to name a host, not an IP address.")
	assert.NotContains(t, html, "Add passkey")

	view.SecondFactor.Available = false
	assert.NotContains(t, uitest.Render(t, Page(view)), "passkeys-title", "no seal key, no passkeys card")
}

// TestPasskeyDialogs covers the passkey dialogs. The add form runs the
// passkey script with its begin path and keeps a refused name. The rename
// form keeps the passkey's name. Removing the last factor warns about the
// codes. Removing the app with a passkey left keeps them.
func TestPasskeyDialogs(t *testing.T) {
	t.Parallel()

	view := testView()
	view.Dialog = &FactorDialog{
		Kind: DialogAddPasskey, Error: "Enter a name of 1 to 64 characters.",
		Passkey: &PasskeyRow{ID: "", Name: "Work laptop", Added: "", LastUsed: ""},
	}

	html := uitest.Render(t, Page(view))
	for _, part := range []string{
		`data-passkey="register"`, `data-passkey-begin="/account/passkeys/begin"`, `name="response"`,
		`data-passkey-error hidden`, `name="name" value="Work laptop"`, `name="current"`,
		"Enter a name of 1 to 64 characters.",
	} {
		assert.Contains(t, html, part)
	}

	view.Dialog = &FactorDialog{Kind: DialogRenamePasskey, Passkey: &PasskeyRow{ID: "YQ", Name: "Laptop"}}
	html = uitest.Render(t, Page(view))
	assert.Contains(t, html, `action="/account/passkeys/YQ/rename"`)
	assert.Contains(t, html, `name="name" value="Laptop"`)

	view.Dialog = &FactorDialog{Kind: DialogRemovePasskey, Passkey: &PasskeyRow{ID: "YQ", Name: "Laptop"}}
	html = uitest.Render(t, Page(view))
	assert.Contains(t, html, "Remove Laptop?")
	assert.Contains(t, html, `action="/account/passkeys/YQ/remove"`)
	assert.Contains(t, html, "Your recovery codes stop working too.")
	assert.Contains(t, html, `text-critical-text hover:bg-critical-soft">Remove passkey</button>`, "removal is critical")

	view.Dialog.KeepsCodes = true
	assert.NotContains(t, uitest.Render(t, Page(view)), "recovery codes stop working")

	view.Dialog = &FactorDialog{Kind: DialogRemoveApp, KeepsCodes: true}
	assert.Contains(t, uitest.Render(t, Page(view)), "Your passkeys still sign you in.")
}
