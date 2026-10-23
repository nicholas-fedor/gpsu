// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSQLitePragmas covers the settings of a SQLite connection. Temporary
// sorts stay in memory. A container with a read-only root has no directory
// for them. The write-ahead log and foreign keys are on.
func TestSQLitePragmas(t *testing.T) {
	t.Parallel()

	store := openStore(t, DriverSQLite, sqliteSource(t))

	for pragma, want := range map[string]string{"temp_store": "2", "foreign_keys": "1", "journal_mode": "wal"} {
		var got string

		require.NoError(t, store.db.QueryRowContext(t.Context(), "PRAGMA "+pragma).Scan(&got), pragma)
		assert.Equal(t, want, got, pragma)
	}
}
