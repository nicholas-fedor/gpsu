// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// notificationsView is a page with one target of each kind and a
// notification some target did not get.
func notificationsView() Notifications {
	return Notifications{
		Editor:   &Editor{ID: "t1", Name: "team", Minimum: "critical", HasURL: true, Enabled: true},
		Deleting: nil, Notice: "", Error: "", CSRFToken: "token", KeyLine: "Sealed", Counts: "1 · 3", Older: "/older",
		Tabs: []Tab{{Label: "Notifications", Href: "/settings/notifications", Active: true}},
		Targets: []TargetRow{
			{ID: "config-phone", Name: "phone", Minimum: "Warning", SendsTo: "gotify://gotify.lan", MinimumTone: ui.ToneWarn, FromConfig: true},
			{ID: "t1", Name: "team", Minimum: "Critical", SendsTo: "ntfy://ntfy.sh", MinimumTone: ui.ToneCritical},
			{ID: "t2", Name: "pager", Minimum: "Info", SendsTo: "gotify://gotify.lan", MinimumTone: ui.ToneNormal, Disabled: true},
			{ID: "t3", Name: "old-chat", Minimum: "Info", SendsTo: "discord://", MinimumTone: ui.ToneNormal, NeedsURL: true},
		},
		History: []HistoryRow{{
			ID: "n1", Time: "10-22 14:05", Severity: "Critical", Title: "r730xd handed fan control to the iDRAC",
			Delivery: "phone sent · team failed", Reasons: "team: 401", Tone: ui.ToneCritical, Trouble: true,
		}},
		Events: []EventRow{{Event: "A scheduled backup fails", Severity: "Warning", Tone: ui.ToneWarn}},
		Off:    false, Editable: true,
	}
}

// TestNotificationsPage covers the page with a key. Each kind of target
// shows its source and the actions it allows. A target from the
// configuration file cannot change. One whose URL is gone cannot be tested.
// The editor never holds a URL.
func TestNotificationsPage(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, NotificationsPage(notificationsView()))

	for _, part := range []string{
		">Config<", ">Enter URL again<", "Web UI · off", `href="/settings/notifications?edit=t1"`,
		`action="/settings/notifications/config-phone/test"`, `href="/older"`, "phone sent · team failed",
		`popovertarget="reasons-n1"`, "Edit target · team", `formaction="/settings/notifications/t1/test"`,
		`name="minSeverity" value="critical" checked`, `name="_csrf" value="token"`, "/run/secrets/notify-url\n      minSeverity: warning",
		"A scheduled backup fails", "Add target",
	} {
		assert.Contains(t, html, part)
	}

	for _, missing := range []string{
		`href="/settings/notifications?edit=config-phone"`, `action="/settings/notifications/t3/test"`, "alertdialog",
	} {
		assert.NotContains(t, html, missing)
	}
}

// TestNotificationsPageStates covers a new target in the editor, the
// confirmation of a delete, a page that cannot change targets, and a gpsu
// without notifications.
func TestNotificationsPageStates(t *testing.T) {
	t.Parallel()

	adding := notificationsView()
	adding.Editor = &Editor{ID: "", Name: "", Minimum: "warning", HasURL: false, Enabled: true}
	adding.Deleting = &adding.Targets[1]

	html := uitest.Render(t, NotificationsPage(adding))
	assert.Contains(t, html, `action="/settings/notifications"`)
	assert.Contains(t, html, "The shoutrrr URL of the service to notify.")
	assert.Contains(t, html, `role="alertdialog"`)
	assert.Contains(t, html, `action="/settings/notifications/t1/delete"`)
	assert.NotContains(t, html, "Send test")

	readOnly := notificationsView()
	readOnly.Editor, readOnly.Editable = nil, false

	html = uitest.Render(t, NotificationsPage(readOnly))
	assert.NotContains(t, html, "editor-title")
	assert.NotContains(t, html, "?edit=t1")

	empty := Notifications{Tabs: nil, Off: false, Editable: false}

	html = uitest.Render(t, NotificationsPage(empty))
	assert.Contains(t, html, "No targets yet.")
	assert.Contains(t, html, "Nothing sent yet.")

	html = uitest.Render(t, NotificationsPage(Notifications{Off: true}))
	assert.Contains(t, html, "Notifications are off")
	assert.NotContains(t, html, "targets-title")
}
