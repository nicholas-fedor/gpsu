// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNotificationTargets covers keeping targets set in the web UI. A target
// is added and replaced by its ID. Targets list by name. A name is unique.
// A target is deleted. One that does not exist is not found.
func TestNotificationTargets(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			ctx := t.Context()

			phone := NotificationTarget{
				Updated: time.UnixMilli(clockMs + 1000), ID: "id-phone", Name: "phone", Display: "gotify://gotify.lan",
				KeyID: "k1", UpdatedBy: "sam", SealedURL: []byte{1, 2, 3}, MinSeverity: 2, Enabled: true,
			}
			team := phone
			team.ID, team.Name, team.Enabled = "id-team", "team", false

			require.NoError(t, store.SaveNotificationTarget(ctx, &team))
			require.NoError(t, store.SaveNotificationTarget(ctx, &phone))

			phone.MinSeverity, phone.SealedURL = 3, []byte{4, 5}
			require.NoError(t, store.SaveNotificationTarget(ctx, &phone))

			targets, err := store.NotificationTargets(ctx)
			require.NoError(t, err)
			assert.Equal(t, []NotificationTarget{phone, team}, targets)

			clash := team
			clash.ID = "id-other"
			require.Error(t, store.SaveNotificationTarget(ctx, &clash), "a name is unique")

			require.NoError(t, store.DeleteNotificationTarget(ctx, "id-team"))
			require.ErrorIs(t, store.DeleteNotificationTarget(ctx, "id-team"), ErrNotFound)

			targets, err = store.NotificationTargets(ctx)
			require.NoError(t, err)
			assert.Equal(t, []NotificationTarget{phone}, targets)
		})
	}
}

// TestNotificationHistory covers recording notifications. A record is
// replaced by its ID as its deliveries finish. History lists newest first. It
// pages back from a time and stops at its limit.
func TestNotificationHistory(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			ctx := t.Context()

			for i := range 3 {
				require.NoError(t, store.SaveNotification(ctx, &NotificationRecord{
					Time: time.UnixMilli(clockMs + int64(1000*(i+1))), ID: string(rune('a' + i)), Server: "r730xd",
					Title: "t", Deliveries: `[]`, Severity: 2,
				}))
			}

			require.NoError(t, store.SaveNotification(ctx, &NotificationRecord{
				Time: time.UnixMilli(clockMs + 1000), ID: "a", Server: "r730xd", Title: "t",
				Deliveries: `[{"target":"phone","outcome":"sent"}]`, Severity: 2,
			}))

			records, err := store.NotificationHistory(ctx, time.Time{}, 2)
			require.NoError(t, err)
			require.Len(t, records, 2)
			assert.Equal(t, []string{"c", "b"}, []string{records[0].ID, records[1].ID})

			records, err = store.NotificationHistory(ctx, records[1].Time, 10)
			require.NoError(t, err)
			require.Len(t, records, 1)
			assert.JSONEq(t, `[{"target":"phone","outcome":"sent"}]`, records[0].Deliveries)
			assert.Equal(t, time.UnixMilli(clockMs+1000), records[0].Time)
		})
	}
}
