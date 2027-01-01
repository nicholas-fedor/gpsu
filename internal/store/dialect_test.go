// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"database/sql"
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

// TestSnapshotSeesOneMoment covers the options of a backup's read. A row that
// another connection commits during the read stays out of it. A backup then
// never holds one table's rows from before a change and another's from after.
// SQLite runs on one connection, so no other transaction can commit during
// the read.
func TestSnapshotSeesOneMoment(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			if database.driver == DriverSQLite {
				t.Skip("one SQLite connection runs one transaction at a time")
			}

			store := storeOf(t, database)
			_, err := store.db.ExecContext(t.Context(), "CREATE TABLE snapshot_probe (n INTEGER)")
			require.NoError(t, err)

			count := func(tx *sql.Tx) int {
				var n int

				require.NoError(t, tx.QueryRowContext(t.Context(), "SELECT count(*) FROM snapshot_probe").Scan(&n))

				return n
			}

			err = store.inTx(t.Context(), store.dialect.snapshot, "probe", func(tx *sql.Tx) error {
				before := count(tx)

				_, insertErr := store.db.ExecContext(t.Context(), "INSERT INTO snapshot_probe (n) VALUES (1)")
				require.NoError(t, insertErr)

				assert.Equal(t, before, count(tx))

				return nil
			})
			require.NoError(t, err)
		})
	}
}

// TestBreachOf covers statements that fail without breaking a constraint. A
// restore then reports the failure itself rather than blaming an entry of the
// backup.
func TestBreachOf(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			_, err := store.db.ExecContext(t.Context(), "INSERT INTO missing_table (n) VALUES (1)")
			require.Error(t, err)

			assert.Equal(t, breachNone, store.dialect.breachOf(err))
			assert.Equal(t, breachNone, store.dialect.breachOf(sql.ErrConnDone))
			assert.Equal(t, breachNone, store.dialect.breachOf(nil))
		})
	}
}
