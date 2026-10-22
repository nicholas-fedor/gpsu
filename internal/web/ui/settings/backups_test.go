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
// links to its download and its review. The plan shows its facts, and both
// forms carry the CSRF token.
func TestBackupsPage(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, BackupsPage(Backups{
		Review: nil, Last: "Last backup 2026-10-21 03:00", Notice: "Backup made.", Error: "", CSRFToken: "token",
		Tabs: []Tab{{Label: "Backups", Href: "/settings/backups", Active: true}},
		Rows: []BackupRow{{
			ID: "20261021T100000Z-scheduled", Time: "2026-10-21 03:00", Kind: "Scheduled", Contents: "2 users",
			Size: "3 KB", Tone: ui.ToneNormal,
		}},
		Plan: []Fact{{Label: "Schedule", Value: "Daily at 03:00"}},
	}))

	for _, part := range []string{
		"Last backup 2026-10-21 03:00", "Backup made.", `href="/settings/backups/20261021T100000Z-scheduled/download"`,
		`href="/settings/backups?restore=20261021T100000Z-scheduled"`, ">Scheduled<", "Daily at 03:00",
		`enctype="multipart/form-data"`, `name="_csrf" value="token"`,
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, "alertdialog")
}

// TestBackupsPageEmpty covers the page before the first backup.
func TestBackupsPageEmpty(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, BackupsPage(Backups{
		Review: nil, Last: "", Notice: "", Error: "", CSRFToken: "token", Tabs: nil, Rows: nil, Plan: nil,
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
		Last: "", Notice: "", Error: "", CSRFToken: "token", Tabs: nil, Rows: nil, Plan: nil,
	}))

	for _, part := range []string{
		"Restore the backup from 2026-10-21 03:00?", `action="/settings/backups/20261021T100000Z-manual/restore"`,
		`name="users" value="on" checked`, `name="settings" value="on" checked`,
		`name="dashboards" value="on" checked`, "Sam becomes a viewer.", "takes admin away from you",
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, `name="tokens" value="on" checked`)
}
