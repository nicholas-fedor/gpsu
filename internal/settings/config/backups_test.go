// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBackupSettings covers the backup settings. Left out, they take their
// defaults. A time of day sets the daily backup. The value "off" turns it off.
// A time or a number kept that cannot apply is refused.
func TestBackupSettings(t *testing.T) {
	t.Parallel()

	defaults, err := BackupSettings{}.Resolve()
	require.NoError(t, err)
	assert.Equal(t, Backups{Dir: DefaultBackupDir, Hour: 3, Minute: 0, Keep: DefaultBackupKeep, Scheduled: true},
		defaults)

	set, err := BackupSettings{Keep: new(5), Dir: "/backups", At: "22:45"}.Resolve()
	require.NoError(t, err)
	assert.Equal(t, Backups{Dir: "/backups", Hour: 22, Minute: 45, Keep: 5, Scheduled: true}, set)

	off, err := BackupSettings{At: "off"}.Resolve()
	require.NoError(t, err)
	assert.False(t, off.Scheduled)

	for name, settings := range map[string]BackupSettings{
		"time": {At: "25:00"}, "word": {At: "nightly"}, "none kept": {Keep: new(0)}, "too many": {Keep: new(1001)},
	} {
		_, err = settings.Resolve()
		require.ErrorIs(t, err, ErrInvalidSetting, name)
	}
}
