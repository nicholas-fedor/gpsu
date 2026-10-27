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
	user.SecondFactor = &ui.SecondFactor{Added: "10-21 08:40", LastUsed: "never", RecoveryCodes: "8", App: true}

	html := uitest.Render(t, UserPage(user))
	assert.Contains(t, html, "Current: Enabled")
	assert.Contains(t, html, `href="/users/jordan?confirm=remove-app"`)

	user.ConfirmRemoveApp = &Confirm{Effect: "", Actor: "Nick Fedor"}
	html = uitest.Render(t, UserPage(user))

	for _, part := range []string{
		`role="alertdialog"`, "Remove Jordan Lee's authenticator app?", "Jordan Lee signs in with a password alone.",
		"In the audit log as Nick Fedor.", `action="/users/jordan/second-factor/remove"`,
	} {
		assert.Contains(t, html, part)
	}

	user.ConfirmRemoveApp, user.Self = nil, true
	html = uitest.Render(t, UserPage(user))
	assert.Contains(t, html, "Change yours on My account")
	assert.NotContains(t, html, "confirm=remove-app")

	user.Self, user.Protected, user.Owner = false, true, true
	assert.NotContains(t, uitest.Render(t, UserPage(user)), "confirm=remove-app")

	user.Protected, user.Owner = false, false
	user.SecondFactor = &ui.SecondFactor{Added: "", LastUsed: "never", RecoveryCodes: "0", App: false}
	assert.Contains(t, uitest.Render(t, UserPage(user)), "Jordan Lee can add an authenticator app on My account.")

	user.RequiresSecondFactor = true
	assert.Contains(t, uitest.Render(t, UserPage(user)), "Jordan Lee adds an authenticator app at their next sign-in.")
}
