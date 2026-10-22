// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// TestOverrides covers an override's life. It is saved and replaced. It
// expires or is cleared.
func TestOverrides(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			fixed := control.Override{
				Expires: time.UnixMilli(10 * minute), Actor: "admin", Kind: control.OverrideFixed, Percent: 30,
			}
			auto := control.Override{
				Expires: time.UnixMilli(20 * minute), Actor: "other", Kind: control.OverrideAuto, Percent: 0,
			}

			require.NoError(t, store.SaveOverride(t.Context(), "r730xd", &fixed))
			require.NoError(t, store.SaveOverride(t.Context(), "r720", &fixed))
			require.NoError(t, store.SaveOverride(t.Context(), "r720", &auto))

			overrides, err := store.Overrides(t.Context(), time.UnixMilli(minute))
			require.NoError(t, err)
			assert.Equal(t, map[string]control.Override{"r730xd": fixed, "r720": auto}, overrides)

			overrides, err = store.Overrides(t.Context(), time.UnixMilli(15*minute))
			require.NoError(t, err)
			assert.Equal(t, map[string]control.Override{"r720": auto}, overrides, "the fixed override expired")

			require.NoError(t, store.ClearOverride(t.Context(), "r720"))

			overrides, err = store.Overrides(t.Context(), time.UnixMilli(minute))
			require.NoError(t, err)
			assert.Equal(t, map[string]control.Override{"r730xd": fixed}, overrides)

			require.NoError(t, store.db.Close())
			require.Error(t, store.SaveOverride(t.Context(), "a", &fixed))
			require.Error(t, store.ClearOverride(t.Context(), "a"))

			_, err = store.Overrides(t.Context(), time.UnixMilli(0))
			require.Error(t, err)
		})
	}
}
