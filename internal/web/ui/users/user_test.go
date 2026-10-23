// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// testUser returns an operator's page as an admin sees it.
//
// Returns:
//   - User: the page.
func testUser() User {
	return User{
		Base: "/users/jordan", Name: "Jordan Lee", Email: "jordan@example.com", Subject: "9f3c51e0", Role: "Operator",
		Status: "Active", GroupRole: "Viewer", Override: "operator", FirstSeen: "2026-09-02", LastSeen: "10-20 18:02",
		TokenAccess: "Tokens only read", CSRFToken: "token", RoleTone: ui.ToneInfo, StatusTone: ui.ToneNormal,
		Logins: []ui.Login{{ID: "l1", Kind: "Browser", Client: "Firefox on Linux"}},
		Tokens: []ui.Token{{ID: "t1", Name: "cron"}},
	}
}

// TestUserPage covers a user's page. Its forms post under the user's path.
// The role set in gpsu is chosen. An active user can be disabled after a
// review. Errors and notices show above the cards.
func TestUserPage(t *testing.T) {
	t.Parallel()

	user := testUser()
	user.Error, user.Notice = "The change would leave no enabled admin.", "Role saved."

	html := uitest.Render(t, UserPage(user))

	for _, part := range []string{
		"Jordan Lee", "jordan@example.com · ", "first signed in 2026-09-02", `action="/users/jordan/sign-out"`,
		`action="/users/jordan/logins/l1/revoke"`, `action="/users/jordan/tokens/t1/revoke"`, "Tokens only read.",
		`action="/users/jordan/role"`, `<option value="operator" selected>Operator</option>`, "Groups give Viewer.",
		`href="/users/jordan?confirm=disable"`, `role="alert"`, "Role saved.", `popovertarget="role-tip"`,
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, "alertdialog")
	assert.NotContains(t, html, "/enable")
}

// TestUserPageDisabled covers a disabled user. They can be enabled again.
func TestUserPageDisabled(t *testing.T) {
	t.Parallel()

	user := testUser()
	user.Disabled = true

	html := uitest.Render(t, UserPage(user))
	assert.Contains(t, html, `action="/users/jordan/enable"`)
	assert.NotContains(t, html, "?confirm=disable")
}

// TestDisableDialog covers the review before disabling. It says what stops at
// once and who the audit log records. The name must be typed to confirm.
func TestDisableDialog(t *testing.T) {
	t.Parallel()

	user := testUser()
	user.Confirm = &Confirm{Effect: "2 logins and 1 API token stop working.", Actor: "Nick Fedor"}

	html := uitest.Render(t, UserPage(user))
	assert.Contains(t, html, `role="alertdialog"`)
	assert.Contains(t, html, "Disable Jordan Lee?")
	assert.Contains(t, html, "2 logins and 1 API token stop working.")
	assert.Contains(t, html, "In the audit log as Nick Fedor.")
	assert.Contains(t, html, `action="/users/jordan/disable"`)
	assert.Contains(t, html, "Type Jordan Lee to confirm")
}
