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

	// Dir is the directory the backups live in.
	Dir string

	// History sets how long the history stays.
	History History

	// Tabs are the Settings pages' tabs.
	Tabs []Tab

	// Rows list the backups from newest to oldest.
	Rows []BackupRow

	// Plan sets when backups are made and how many stay.
	Plan BackupPlan
}

// History is the History card. It sets how long the history stays.
type History struct {
	// Raw is how long every reading stays.
	Raw Field

	// Rollup is how long the five-minute summaries stay.
	Rollup Field
}

// BackupPlan is the Automatic backups card. It sets when the daily backup
// runs and how many backups stay.
type BackupPlan struct {
	// At is the time of day of the daily backup, such as "03:00".
	At string

	// Zone names the time zone the time of day is in, such as "UTC".
	Zone string

	// Keep is how many backups stay.
	Keep Field

	// Daily reports a daily backup.
	Daily bool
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

	// OwnerKept says that the owner's account and API tokens stay as they are.
	OwnerKept bool

	// LocksOut warns that the admin restoring would lose admin.
	LocksOut bool

	// CurvesChosen starts the curves chosen. That is the case on a gpsu
	// without curves of its own.
	CurvesChosen bool

	// ServersChosen starts the servers chosen. That is the case on a gpsu
	// without servers of its own.
	ServersChosen bool
}
