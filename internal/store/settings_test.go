// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSettings covers a setting's life. A setting is missing until put and
// replaced by a second put. It is missing again once deleted.
func TestSettings(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(minute)

			_, err := store.Setting(t.Context(), "access")
			require.ErrorIs(t, err, ErrNotFound)

			require.NoError(t, store.PutSetting(t.Context(), "access", `{"a":1}`, now, "admin"))
			require.NoError(t, store.PutSetting(t.Context(), "access", `{"a":2}`, now, "admin"))

			value, err := store.Setting(t.Context(), "access")
			require.NoError(t, err)
			assert.JSONEq(t, `{"a":2}`, value)

			require.NoError(t, store.DeleteSetting(t.Context(), "access"))

			_, err = store.Setting(t.Context(), "access")
			require.ErrorIs(t, err, ErrNotFound)
		})
	}
}

// TestPreferences covers a user's preferences. They are missing until saved
// and replaced by a second save. They are refused for a user never seen.
func TestPreferences(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(minute)

			see(t, store, "sam", "viewer", now)

			_, err := store.Preferences(t.Context(), "sam")
			require.ErrorIs(t, err, ErrNotFound)

			require.NoError(t, store.PutPreferences(t.Context(), "sam", `{"theme":"light"}`, now))
			require.NoError(t, store.PutPreferences(t.Context(), "sam", `{"theme":"dark"}`, now))

			value, err := store.Preferences(t.Context(), "sam")
			require.NoError(t, err)
			assert.JSONEq(t, `{"theme":"dark"}`, value)

			require.Error(t, store.PutPreferences(t.Context(), "nobody", `{}`, now))
		})
	}
}

// TestDashboards covers dashboards. A dashboard is created and listed by
// owner and by sharing. An update leaves its owner unchanged. A dashboard can
// be deleted, and a missing one is reported as not found.
func TestDashboards(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(minute)

			see(t, store, "nick", "admin", now)
			see(t, store, "sam", "viewer", now)

			fleet := Dashboard{
				Created: now, Updated: now, ID: "d1", Owner: "nick", Name: "Fleet", Layout: `{"widgets":[]}`,
				Shared: true,
			}
			mine := Dashboard{
				Created: now.Add(time.Minute), Updated: now.Add(time.Minute), ID: "d2", Owner: "sam", Name: "Mine",
				Layout: `{"widgets":[]}`, Shared: false,
			}

			require.NoError(t, store.CreateDashboard(t.Context(), &fleet))
			require.NoError(t, store.CreateDashboard(t.Context(), &mine))

			own, err := store.OwnDashboards(t.Context(), "sam")
			require.NoError(t, err)
			assert.Equal(t, []Dashboard{mine}, own)

			shared, err := store.SharedDashboards(t.Context())
			require.NoError(t, err)
			assert.Equal(t, []Dashboard{fleet}, shared)

			changed := mine
			changed.Owner = "nick"
			changed.Name, changed.Shared, changed.Layout = "Renamed", true, `{"widgets":[{}]}`
			changed.Updated = now.Add(time.Hour)
			require.NoError(t, store.UpdateDashboard(t.Context(), &changed))

			got, err := store.GetDashboard(t.Context(), "d2")
			require.NoError(t, err)
			assert.Equal(t, "sam", got.Owner)
			assert.Equal(t, "Renamed", got.Name)
			assert.True(t, got.Shared)
			assert.Equal(t, mine.Created, got.Created)
			assert.Equal(t, changed.Updated, got.Updated)

			require.NoError(t, store.DeleteDashboard(t.Context(), "d2"))

			_, err = store.GetDashboard(t.Context(), "d2")
			require.ErrorIs(t, err, ErrNotFound)
			require.ErrorIs(t, store.DeleteDashboard(t.Context(), "d2"), ErrNotFound)
			require.ErrorIs(t, store.UpdateDashboard(t.Context(), &changed), ErrNotFound)
		})
	}
}
