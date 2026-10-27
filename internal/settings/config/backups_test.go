// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestBackupSettings covers the backups' directory. Left out, it takes its
// default.
func TestBackupSettings(t *testing.T) {
	t.Parallel()

	assert.Equal(t, Backups{Dir: DefaultBackupDir}, BackupSettings{}.Resolve())
	assert.Equal(t, Backups{Dir: "/backups"}, BackupSettings{Dir: "/backups"}.Resolve())
}
