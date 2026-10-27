// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestSecondFactorCard covers the card on a user's page. Another admin can
// remove the app after a review. The admin's own page leads to My account.
// The owner's page seen by another admin has no button. A user without an
// app is told whether they must add one.
func TestSecondFactorCard(t *testing.T) {
	t.Parallel()

	user := testUser()
	user.Kind = KindPassword
	user.SecondFactor = &ui.SecondFactor{Added: "10-21 08:40", LastUsed: "never", RecoveryCodes: "8", App: true, Enabled: true}

	html := uitest.Render(t, UserPage(user))
	assert.Contains(t, html, "Current: Enabled")
	assert.Contains(t, html, `href="/users/jordan?confirm=remove-factors"`)

	user.ConfirmRemoveFactors = &Confirm{Effect: "", Actor: "Nick Fedor"}
	html = uitest.Render(t, UserPage(user))

	for _, part := range []string{
		`role="alertdialog"`, "Remove Jordan Lee's second factors?", "Jordan Lee signs in with a password alone.",
		"In the audit log as Nick Fedor.", `action="/users/jordan/second-factor/remove"`,
	} {
		assert.Contains(t, html, part)
	}

	user.ConfirmRemoveFactors, user.Self = nil, true
	html = uitest.Render(t, UserPage(user))
	assert.Contains(t, html, "Change yours on My account")
	assert.NotContains(t, html, "confirm=remove-factors")

	user.Self, user.Protected, user.Owner = false, true, true
	assert.NotContains(t, uitest.Render(t, UserPage(user)), "confirm=remove-factors")

	user.Protected, user.Owner = false, false
	user.SecondFactor = &ui.SecondFactor{Added: "", LastUsed: "never", RecoveryCodes: "0", App: false}
	assert.Contains(t, uitest.Render(t, UserPage(user)), "Jordan Lee can add an authenticator app or a passkey on My account.")

	user.RequiresSecondFactor = true
	assert.Contains(t, uitest.Render(t, UserPage(user)), "Jordan Lee adds an authenticator app or a passkey at their next sign-in.")
}

// TestPasskeyOnlyCard covers a user whose only second factor is a passkey.
// The card counts the passkey and offers to remove the second factors.
func TestPasskeyOnlyCard(t *testing.T) {
	t.Parallel()

	user := testUser()
	user.Kind = KindPassword
	user.SecondFactor = &ui.SecondFactor{
		Added: "", LastUsed: "never", RecoveryCodes: "10", Passkeys: 2, App: false, Enabled: true,
	}

	html := uitest.Render(t, UserPage(user))
	assert.Contains(t, html, "Current: Enabled")
	assert.Contains(t, html, `<dt class="text-text-muted">Passkeys</dt><dd class="text-right font-medium">2</dd>`)
	assert.NotContains(t, html, "Authenticator app")
	assert.Contains(t, html, "Remove second factors")
}
