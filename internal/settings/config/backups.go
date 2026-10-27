// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

// Backups is the resolved configuration of the backups.
type Backups struct {
	// Dir is the directory the backups live in.
	Dir string
}

// DefaultBackupDir is the backups' directory on the persistent volume.
const DefaultBackupDir = "/var/lib/gpsu/backups"
