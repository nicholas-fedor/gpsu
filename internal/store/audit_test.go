// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAudit covers appending events and reading the newest ones first up to a
// limit.
func TestAudit(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			start := Event{Time: time.UnixMilli(clockMs + 1000), Actor: ActorDaemon, Action: ActionStart, Server: "", Detail: "1 server"}
			stop := Event{Time: time.UnixMilli(clockMs + 2000), Actor: ActorDaemon, Action: ActionStop, Server: "", Detail: ""}

			require.NoError(t, store.Audit(t.Context(), start))
			require.NoError(t, store.Audit(t.Context(), stop))

			start.ID, stop.ID = 1, 2

			events, err := store.Events(t.Context(), 10)
			require.NoError(t, err)
			assert.Equal(t, []Event{stop, start}, events)

			events, err = store.Events(t.Context(), 1)
			require.NoError(t, err)
			assert.Equal(t, []Event{stop}, events)
		})
	}
}

// TestQueryEvents covers picking events by time, actor, action, server, and
// detail. A search matches wildcard characters as written. Pages run older
// and newer from an event. A count ignores the page.
func TestQueryEvents(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			for i, event := range []Event{
				{Actor: "nick", Action: "override-set", Server: "r730xd", Detail: "fixed 40% for 2h"},
				{Actor: ActorDaemon, Action: "handoff", Server: "r720", Detail: "inlet 36 °C"},
				{Actor: "nick", Action: "user-changed", Server: "", Detail: "Sam Reyes: role"},
				{Actor: "jordan", Action: "token-created", Server: "", Detail: "home_assistant"},
				{Actor: "nick", Action: "override-set", Server: "r720", Detail: "fixed 50% for 1h"},
			} {
				event.Time = time.UnixMilli(clockMs + int64(i+1)*1000)
				require.NoError(t, store.Audit(t.Context(), event))
			}

			ids := func(query EventQuery) []int64 {
				t.Helper()

				events, err := store.QueryEvents(t.Context(), query)
				require.NoError(t, err)

				picked := make([]int64, 0, len(events))
				for _, event := range events {
					picked = append(picked, event.ID)
				}

				return picked
			}

			assert.Equal(t, []int64{5, 4, 3, 2, 1}, ids(EventQuery{Limit: 10}))
			assert.Equal(t, []int64{5, 3, 1}, ids(EventQuery{Actor: "nick", Limit: 10}))
			assert.Equal(t, []int64{5, 1}, ids(EventQuery{Action: "override-set", Limit: 10}))
			assert.Equal(t, []int64{5, 2}, ids(EventQuery{Server: "r720", Limit: 10}))
			assert.Equal(t, []int64{3}, ids(EventQuery{Search: "SAM", Limit: 10}))
			assert.Equal(t, []int64{5, 1}, ids(EventQuery{Search: "0%", Limit: 10}))
			assert.Equal(t, []int64{4}, ids(EventQuery{Search: "_", Limit: 10}), "an underscore is not a wildcard")
			assert.Equal(t, []int64{4, 3, 2}, ids(EventQuery{
				From: time.UnixMilli(clockMs + 2000), To: time.UnixMilli(clockMs + 4000), Limit: 10,
			}))

			assert.Equal(t, []int64{5, 4}, ids(EventQuery{Limit: 2}))
			assert.Equal(t, []int64{3, 2}, ids(EventQuery{Before: 4, Limit: 2}), "older from an event")
			assert.Equal(t, []int64{3, 2}, ids(EventQuery{After: 1, Limit: 2}), "newer from an event, newest first")

			count, err := store.CountEvents(t.Context(), EventQuery{Actor: "nick", Before: 3, Limit: 1})
			require.NoError(t, err)
			assert.Equal(t, 3, count)

			event, err := store.Event(t.Context(), 2)
			require.NoError(t, err)
			assert.Equal(t, "handoff", event.Action)

			_, err = store.Event(t.Context(), 99)
			require.ErrorIs(t, err, ErrNotFound)

			actors, actions, err := store.EventValues(t.Context())
			require.NoError(t, err)
			assert.Equal(t, []string{ActorDaemon, "jordan", "nick"}, actors)
			assert.Equal(t, []string{"handoff", "override-set", "token-created", "user-changed"}, actions)
		})
	}
}

// TestAuditClosed covers a closed database failing every read and write.
func TestAuditClosed(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			require.NoError(t, store.db.Close())

			require.Error(t, store.Audit(t.Context(), Event{}))

			_, err := store.Events(t.Context(), 1)
			require.Error(t, err)

			_, err = store.QueryEvents(t.Context(), EventQuery{Limit: 1})
			require.Error(t, err)

			_, err = store.CountEvents(t.Context(), EventQuery{})
			require.Error(t, err)

			_, err = store.Event(t.Context(), 1)
			require.Error(t, err)

			_, _, err = store.EventValues(t.Context())
			require.Error(t, err)
		})
	}
}
