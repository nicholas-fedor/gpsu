// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// notificationsView is a page with one target in each state and a
// notification some target did not get. Two services are allowed.
func notificationsView() Notifications {
	return Notifications{
		Editor:   &Editor{ID: "t1", Name: "team", Minimum: "critical", HasURL: true, Enabled: true},
		Deleting: nil, Notice: "", Error: "", CSRFToken: "token", Older: "/older",
		Tabs: []Tab{{Label: "Notifications", Href: "/settings/notifications", Active: true}},
		Targets: []TargetRow{
			{ID: "t0", Name: "phone", Minimum: "Warning", SendsTo: "gotify://gotify.lan", MinimumTone: ui.ToneWarn},
			{ID: "t1", Name: "team", Minimum: "Critical", SendsTo: "ntfy://ntfy.sh", MinimumTone: ui.ToneCritical},
			{ID: "t2", Name: "pager", Minimum: "Info", SendsTo: "gotify://gotify.lan", MinimumTone: ui.ToneNormal, Disabled: true},
			{ID: "t3", Name: "old-chat", Minimum: "Info", SendsTo: "discord://", MinimumTone: ui.ToneNormal, NeedsURL: true},
		},
		History: []HistoryRow{{
			ID: "n1", Time: "10-22 14:05", Severity: "Critical", Title: "r730xd handed fan control to the iDRAC",
			Delivery: "phone sent · team failed", Reasons: "team: 401", Tone: ui.ToneCritical, Trouble: true,
		}},
		Events: []EventRow{{Event: "A scheduled backup fails", Severity: "Warning", Tone: ui.ToneWarn}},
		Rules: Rules{
			Services:     []Choice{{Value: "gotify", Label: "gotify", Chosen: true}, {Value: "slack", Label: "slack"}},
			AllowPrivate: true,
		},
		Editable: true,
	}
}

// TestNotificationsPage covers the page with a key. Each target shows its
// state and the actions it allows. One whose URL is gone cannot be tested.
// The editor never holds a saved URL. It shows a typed one as typed and links
// Shoutrrr's services list and Playground. The delivery rules show the policy.
func TestNotificationsPage(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, NotificationsPage(notificationsView()))

	for _, part := range []string{
		">Enter URL again<", "Disabled", "Enabled", `href="/settings/notifications?edit=t0"`,
		`action="/settings/notifications/t0/test"`, `href="/older"`, "phone sent · team failed",
		`popovertarget="reasons-n1"`, "Edit target · team", `name="id" value="t1"`,
		`formaction="/settings/notifications/test"`, `hx-post="/settings/notifications/test"`,
		`hx-target="#test-result"`, `<div id="test-result" aria-live="polite"></div>`,
		`name="minSeverity" value="critical" checked`, `name="_csrf" value="token"`,
		"A scheduled backup fails", `action="/settings/notifications/policy"`,
		`type="text" id="target-url" name="url"`, `spellcheck="false"`, "A URL is saved. Enter a new one to replace it.",
		`href="https://shoutrrr.nickfedor.com/latest/services/overview/" target="_blank" rel="noopener noreferrer"`,
		`href="https://shoutrrr.nickfedor.com/latest/playground/" target="_blank" rel="noopener noreferrer"`,
		`name="private" value="on" checked`, `name="services" value="gotify" checked`,
		`name="services" value="slack" class`,
	} {
		assert.Contains(t, html, part)
	}

	for _, missing := range []string{
		`action="/settings/notifications/t3/test"`, "alertdialog", "configuration file", "Add target",
		`type="password"`, "Seal key needed",
	} {
		assert.NotContains(t, html, missing)
	}
}

// TestTestResult covers a test's result. A sent test reads as good news. A
// failed one reads as an error.
func TestTestResult(t *testing.T) {
	t.Parallel()

	assert.Equal(t, `<p class="text-xs text-ok-text" role="status">Sent.</p>`, uitest.Render(t, TestResult(true, "Sent.")))
	assert.Contains(t, uitest.Render(t, TestResult(false, "Failed.")), `class="text-xs text-critical-text"`)
}

// TestNotificationsPageStates covers a new target in the editor and the
// confirmation of a delete. It also covers a page that cannot change targets
// and a page without targets.
func TestNotificationsPageStates(t *testing.T) {
	t.Parallel()

	adding := notificationsView()
	adding.Editor = &Editor{ID: "", Name: "", Minimum: "warning", HasURL: false, Enabled: true}
	adding.Deleting = &adding.Targets[1]

	html := uitest.Render(t, NotificationsPage(adding))
	assert.Contains(t, html, `action="/settings/notifications"`)
	assert.Contains(t, html, "gpsu encrypts it with the seal key. It's never shown again once saved.")
	assert.Contains(t, html, `placeholder="ntfy://ntfy.sh/gpsu" required`)
	assert.Contains(t, html, `role="alertdialog"`)
	assert.Contains(t, html, `action="/settings/notifications/t1/delete"`)
	assert.Contains(t, html, "Send test", "a typed URL can be tested before it is saved")
	assert.NotContains(t, html, `name="id"`)

	readOnly := notificationsView()
	readOnly.Editor, readOnly.Editable = nil, false

	html = uitest.Render(t, NotificationsPage(readOnly))
	assert.NotContains(t, html, "editor-title")
	assert.NotContains(t, html, "?edit=t1")
	assert.Contains(t, html, "Seal key needed")
	assert.Contains(t, html, "Set GPSU_SEAL_KEY_FILE or GPSU_SEAL_KEY_VAULT, then restart gpsu.")

	empty := Notifications{Tabs: nil, Editable: false}

	html = uitest.Render(t, NotificationsPage(empty))
	assert.Contains(t, html, "No targets yet.")
	assert.Contains(t, html, "Nothing sent yet.")
}
