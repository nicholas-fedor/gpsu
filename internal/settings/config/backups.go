// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

// BackupSettings configure where the backups live. Admins set when they are
// made and how many stay on the Backups page.
type BackupSettings struct {
	// Dir is the directory the backups live in on the persistent volume.
	Dir string `json:"dir,omitempty" yaml:"dir,omitempty"`
}

// Backups is the resolved configuration of the backups.
type Backups struct {
	// Dir is the directory the backups live in.
	Dir string
}

// DefaultBackupDir is the backups' directory on the persistent volume.
const DefaultBackupDir = "/var/lib/gpsu/backups"

// Resolve applies the defaults to the backup settings.
//
// Returns:
//   - Backups: the resolved settings.
func (b BackupSettings) Resolve() Backups {
	if b.Dir == "" {
		return Backups{Dir: DefaultBackupDir}
	}

	return Backups(b)
}
