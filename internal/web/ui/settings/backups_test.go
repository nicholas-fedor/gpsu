// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestBackupsPage covers the Backups page with a backup listed. Each row
// links to its download and its review. The plan's form shows the plan in
// force. Every form carries the CSRF token.
func TestBackupsPage(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, BackupsPage(Backups{
		Review: nil, Last: "Last backup 2026-10-21 03:00", Notice: "Backup made.", Error: "", CSRFToken: "token",
		Tabs: []Tab{{Label: "Backups", Href: "/settings/backups", Active: true}},
		Rows: []BackupRow{{
			ID: "20261021T100000Z-scheduled", Time: "2026-10-21 03:00", Kind: "Scheduled", Contents: "2 users",
			Size: "3 KB", Tone: ui.ToneNormal,
		}},
		Dir: "/var/lib/gpsu/backups",
		Plan: BackupPlan{
			At: "03:00", Zone: "UTC", Daily: true,
			Keep: Field{
				Name: "keep", Label: "Backups kept", Tip: "", Value: "14",
				Options: []Option{{Value: "7", Label: "7 backups"}, {Value: "14", Label: "14 backups"}},
			},
		},
		History: History{
			Raw: Field{
				Name: "raw", Label: "Each reading", Tip: "", Value: "336h",
				Options: []Option{{Value: "72h", Label: "3 days"}, {Value: "336h", Label: "14 days"}},
			},
			Rollup: Field{
				Name: "rollup", Label: "5-minute summaries", Tip: "", Value: "9600h",
				Options: []Option{{Value: "9600h", Label: "400 days"}},
			},
		},
	}))

	for _, part := range []string{
		"Last backup 2026-10-21 03:00", "Backup made.", `href="/settings/backups/20261021T100000Z-scheduled/download"`,
		`href="/settings/backups?restore=20261021T100000Z-scheduled"`, ">Scheduled<", "/var/lib/gpsu/backups",
		`enctype="multipart/form-data"`, `name="_csrf" value="token"`, `action="/settings/backups/plan"`,
		`name="daily" value="on" checked`, `type="time" name="at" value="03:00"`, "In gpsu's time zone, UTC.",
		`<option value="14" selected>14 backups</option>`, `action="/settings/backups/history"`,
		`<option value="336h" selected>14 days</option>`, "Learning reads no further.",
		"gpsu deletes older history within the hour.",
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, "alertdialog")
}

// TestBackupsPageEmpty covers the page before the first backup.
func TestBackupsPageEmpty(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, BackupsPage(Backups{
		Review: nil, Last: "", Notice: "", Error: "", CSRFToken: "token", Tabs: nil, Dir: "", Rows: nil,
		Plan: BackupPlan{At: "", Zone: "", Keep: Field{Name: "", Label: "", Tip: "", Value: "", Options: nil}, Daily: false},
		History: History{
			Raw:    Field{Name: "", Label: "", Tip: "", Value: "", Options: nil},
			Rollup: Field{Name: "", Label: "", Tip: "", Value: "", Options: nil},
		},
	}))

	assert.Contains(t, html, "No backups yet.")
	assert.Contains(t, html, "The first backup appears here once it is made.")
	assert.NotContains(t, html, "<table")
}

// TestReview covers the confirmation of a restore. Users, settings, and
// dashboards start chosen. API tokens start left out. A restore that would
// take admin away warns of it.
func TestReview(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, BackupsPage(Backups{
		Review: &Review{
			ID: "20261021T100000Z-manual", Question: "Restore the backup from 2026-10-21 03:00?",
			Users: "2 users. Logins are kept.", Settings: "No differences.", Dashboards: "1 dashboard.",
			Tokens: "1 token.", Changes: []string{"Sam becomes a viewer"}, LocksOut: true,
		},
		Last: "", Notice: "", Error: "", CSRFToken: "token", Tabs: nil, Dir: "", Rows: nil,
		Plan: BackupPlan{At: "", Zone: "", Keep: Field{Name: "", Label: "", Tip: "", Value: "", Options: nil}, Daily: false},
	}))

	for _, part := range []string{
		"Restore the backup from 2026-10-21 03:00?", `action="/settings/backups/20261021T100000Z-manual/restore"`,
		`name="users" value="on" checked`, `name="settings" value="on" checked`,
		`name="dashboards" value="on" checked`, "Sam becomes a viewer.", "removes your admin access",
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, `name="tokens" value="on" checked`)
	assert.NotContains(t, html, `name="curves"`, "a backup without curves offers none")
}

// TestReviewCurves covers the curves in a restore's review. They show what
// would change for each server. They start chosen when asked.
func TestReviewCurves(t *testing.T) {
	t.Parallel()

	for chosen, want := range map[bool]string{
		true: `name="curves" value="on" checked`, false: `name="curves" value="on" class`,
	} {
		html := uitest.Render(t, BackupsPage(Backups{
			Review: &Review{
				ID: "20261021T100000Z-manual", Question: "Restore?", Curves: "2 revisions. Nothing created since then is lost.",
				CurveChanges: []string{"r730xd runs revision 1"}, CurvesChosen: chosen,
			},
			CSRFToken: "token",
		}))

		assert.Contains(t, html, want)
		assert.Contains(t, html, "2 revisions. Nothing created since then is lost.")
		assert.Contains(t, html, "r730xd runs revision 1.")
	}
}

// TestReviewServers covers the servers in a restore. They start unchosen on
// a gpsu that has servers. They start chosen on one without. Each server the
// restore would change is named. A backup without servers offers none.
func TestReviewServers(t *testing.T) {
	t.Parallel()

	for chosen, want := range map[bool]string{
		true: `name="servers" value="on" checked`, false: `name="servers" value="on" class`,
	} {
		html := uitest.Render(t, BackupsPage(Backups{
			Review: &Review{
				ID: "20261021T100000Z-manual", Question: "Restore?", Servers: "2 servers. A changed server's controller restarts.",
				ServerChanges: []string{"r720 comes back"}, ServersChosen: chosen,
			},
			CSRFToken: "token",
		}))

		assert.Contains(t, html, want)
		assert.Contains(t, html, "2 servers. A changed server&#39;s controller restarts.")
		assert.Contains(t, html, "r720 comes back.")
	}

	html := uitest.Render(t, BackupsPage(Backups{
		Review: &Review{ID: "20261021T100000Z-manual", Question: "Restore?"}, CSRFToken: "token",
	}))
	assert.NotContains(t, html, `name="servers"`)
}
