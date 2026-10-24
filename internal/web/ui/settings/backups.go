// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import "github.com/nicholas-fedor/gpsu/internal/web/ui"

// Backups is the Backups settings page.
type Backups struct {
	// Review asks to confirm a restore, or is nil.
	Review *Review

	// Last says when the newest backup was made, or is "".
	Last string

	// Notice confirms a change, or is "".
	Notice string

	// Error explains a change that failed, or is "".
	Error string

	// CSRFToken is the session's token. Every form sends it.
	CSRFToken string

	// Tabs are the Settings pages' tabs.
	Tabs []Tab

	// Rows list the backups from newest to oldest.
	Rows []BackupRow

	// Plan says when backups are made and how many stay.
	Plan []Fact
}

// BackupRow is one backup in the list.
type BackupRow struct {
	// ID identifies it.
	ID string

	// Time is when it was made.
	Time string

	// Kind says why it was made.
	Kind string

	// Contents counts what it holds.
	Contents string

	// Size is the file's size.
	Size string

	// Tone is how its kind reads.
	Tone ui.Tone
}

// Review asks to confirm a restore and says what it would change.
type Review struct {
	// ID identifies the backup.
	ID string

	// Question asks to confirm.
	Question string

	// Users says how many users the backup holds.
	Users string

	// Settings says which settings would change.
	Settings string

	// Dashboards says what restoring the dashboards would do.
	Dashboards string

	// Tokens says what restoring the API tokens would do.
	Tokens string

	// Curves says what restoring the curves would do, or is "" for a backup
	// without curves.
	Curves string

	// Servers says what restoring the servers would do, or is "" for a
	// backup without servers.
	Servers string

	// Changes name each user whose role or state goes back.
	Changes []string

	// CurveChanges name each server whose running curve would change.
	CurveChanges []string

	// ServerChanges name each server the restore would change.
	ServerChanges []string

	// LocksOut warns that the admin restoring would lose admin.
	LocksOut bool

	// CurvesChosen starts the curves chosen. That is the case on a gpsu
	// without curves of its own.
	CurvesChosen bool

	// ServersChosen starts the servers chosen. That is the case on a gpsu
	// without servers of its own.
	ServersChosen bool
}

// Fact is one labeled value.
type Fact struct {
	// Label names it.
	Label string

	// Value is its value.
	Value string
}
