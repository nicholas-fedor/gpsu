// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"fmt"
	"time"
)

// BackupSettings configure the backups. Fields left out take their defaults.
type BackupSettings struct {
	// Keep is how many backups stay. Older ones are deleted.
	Keep *int `json:"keep,omitempty" yaml:"keep,omitempty"`

	// Dir is the directory the backups live in on the persistent volume.
	Dir string `json:"dir,omitempty" yaml:"dir,omitempty"`

	// At is the time of day of the daily backup. One example is "03:00". The
	// value "off" turns the daily backup off.
	At string `json:"at,omitempty" yaml:"at,omitempty"`
}

// Backups is the resolved configuration of the backups.
type Backups struct {
	// Dir is the directory the backups live in.
	Dir string

	// Hour is the hour of the daily backup.
	Hour int

	// Minute is its minute.
	Minute int

	// Keep is how many backups stay.
	Keep int

	// Scheduled reports a daily backup. Without one, backups are only made
	// by hand and before a restore.
	Scheduled bool
}

// Backup defaults and bounds.
const (
	// DefaultBackupDir is the backups' directory on the persistent volume.
	DefaultBackupDir = "/var/lib/gpsu/backups"

	// DefaultBackupAt is the time of day of the daily backup.
	DefaultBackupAt = "03:00"

	// DefaultBackupKeep is how many backups stay.
	DefaultBackupKeep = 14

	// maxBackupKeep is the most backups that may stay.
	maxBackupKeep = 1000

	// backupOff turns the daily backup off.
	backupOff = "off"
)

// Errors of the backup settings.
var (
	// errBackupAt reports a time of day that cannot be read.
	errBackupAt = errors.New(`backups.at must be a time of day such as "03:00", or "off"`)

	// errBackupKeep reports a number of backups out of bounds.
	errBackupKeep = fmt.Errorf("backups.keep must be from 1 to %d", maxBackupKeep)
)

// Resolve applies the defaults and checks the backup settings.
//
// Returns:
//   - Backups: the resolved settings.
//   - error: [ErrInvalidSetting] for a time of day or a number kept that
//     cannot apply.
func (b BackupSettings) Resolve() (Backups, error) {
	resolved := Backups{Dir: b.Dir, Hour: 0, Minute: 0, Keep: DefaultBackupKeep, Scheduled: true}
	if resolved.Dir == "" {
		resolved.Dir = DefaultBackupDir
	}

	if b.Keep != nil {
		if *b.Keep < 1 || *b.Keep > maxBackupKeep {
			return Backups{}, fmt.Errorf("%w: %w", ErrInvalidSetting, errBackupKeep)
		}

		resolved.Keep = *b.Keep
	}

	at := b.At
	if at == "" {
		at = DefaultBackupAt
	}

	if at == backupOff {
		resolved.Scheduled = false

		return resolved, nil
	}

	clock, err := time.Parse("15:04", at)
	if err != nil {
		return Backups{}, fmt.Errorf("%w: %w", ErrInvalidSetting, errBackupAt)
	}

	resolved.Hour, resolved.Minute = clock.Hour(), clock.Minute()

	return resolved, nil
}
