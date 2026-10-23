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
		Kind: KindProvider, Base: "/users/jordan", Name: "Jordan Lee", Email: "jordan@example.com", Subject: "9f3c51e0", Role: "Operator",
		Status: "Active", GroupRole: "Viewer", Override: "operator", FirstSeen: "2026-09-02", LastSeen: "10-20 18:02",
		TokenAccess: "Tokens only read", CSRFToken: "token", RoleTone: ui.ToneInfo, StatusTone: ui.ToneNormal,
		Logins: []ui.Login{{ID: "l1", Kind: "Browser", Client: "Firefox on Linux"}},
		Tokens: []ui.Token{{ID: "t1", Name: "cron"}},
	}
}

// TestUserPage covers a user of the identity provider. Its forms post under
// the user's path. The role set in gpsu is chosen, and the group role is one
// choice. An active user can be disabled after a review. Errors and notices
// show above the cards. There is no password card.
func TestUserPage(t *testing.T) {
	t.Parallel()

	user := testUser()
	user.Error, user.Notice = "The change would leave no enabled admin.", "Role saved."

	html := uitest.Render(t, UserPage(user))

	for _, part := range []string{
		"Jordan Lee", "jordan@example.com · ", "first signed in 2026-09-02", `action="/users/jordan/sign-out"`,
		`action="/users/jordan/logins/l1/revoke"`, `action="/users/jordan/tokens/t1/revoke"`, "Tokens only read.",
		`action="/users/jordan/role"`, `<option value="operator" selected>Operator</option>`,
		`<option value="">Use group role</option>`, "Groups give Viewer. A role set here wins until you clear it.",
		`href="/users/jordan?confirm=disable"`, `role="alert"`, "Role saved.", "identity provider still lets",
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, "alertdialog")
	assert.NotContains(t, html, "/enable")
	assert.NotContains(t, html, "password-title")
}

// TestUserPageLocal covers local accounts. One made here takes its role from
// the form alone and offers a reset link. One waiting for setup says so. One
// from the configuration file names its configured role and has no link.
func TestUserPageLocal(t *testing.T) {
	t.Parallel()

	user := testUser()
	user.Kind, user.Account, user.Email = KindPassword, "Local account jordan", ""

	html := uitest.Render(t, UserPage(user))
	for _, part := range []string{
		"Local account jordan · ", "first signed in 2026-09-02", "A local account takes its role from here.",
		`action="/users/jordan/reset-link"`, "The old password works until the link is used.", "Signs in with",
		"They stay listed.",
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, "Use group role")
	assert.NotContains(t, html, "identity provider")

	user.Kind = KindPending
	html = uitest.Render(t, UserPage(user))
	assert.Contains(t, html, "added 2026-09-02")
	assert.Contains(t, html, "Waiting for setup")
	assert.Contains(t, html, "waits for its password")

	user.Kind = KindConfig
	html = uitest.Render(t, UserPage(user))
	assert.Contains(t, html, `<option value="">Use configured role</option>`)
	assert.Contains(t, html, "The configuration file gives Viewer.")
	assert.Contains(t, html, "Set in the configuration file.")
	assert.NotContains(t, html, "reset-link")
}

// TestSetupLinkDialog covers a setup link shown once on a user's page. It
// names the account and holds the link in a read-only field.
func TestSetupLinkDialog(t *testing.T) {
	t.Parallel()

	user := testUser()
	user.Link = &SetupLink{
		URL: "http://gpsu.example/auth/setup/K7Q2", Username: "jordan", Name: "Jordan Lee", Role: "Operator",
		Expires: "2026-10-24 14:05", Done: "/users/jordan",
	}

	html := uitest.Render(t, UserPage(user))
	for _, part := range []string{
		"Send Jordan Lee the setup link", "This is the only time gpsu shows it.", "It expires at 2026-10-24 14:05.",
		`readonly value="http://gpsu.example/auth/setup/K7Q2"`, `href="/users/jordan"`,
	} {
		assert.Contains(t, html, part)
	}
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
