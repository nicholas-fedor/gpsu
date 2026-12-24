// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSessions covers the storage interface. A session is stored and replaced.
// It expires or is deleted. Empty keys and values are ignored.
func TestSessions(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			sessions := NewSessions(storeOf(t, database))
			now := time.UnixMilli(clockMs + 1_000_000)
			sessions.now = func() time.Time { return now }

			value, err := sessions.Get("missing")
			require.NoError(t, err)
			assert.Nil(t, value)

			require.NoError(t, sessions.Set("a", []byte("first"), time.Minute))
			require.NoError(t, sessions.Set("a", []byte("second"), time.Minute))
			require.NoError(t, sessions.Set("forever", []byte("kept"), 0))
			require.NoError(t, sessions.Set("", []byte("ignored"), time.Minute))
			require.NoError(t, sessions.Set("empty", nil, time.Minute))

			value, err = sessions.Get("a")
			require.NoError(t, err)
			assert.Equal(t, []byte("second"), value)

			value, err = sessions.Get("empty")
			require.NoError(t, err)
			assert.Nil(t, value)

			now = now.Add(time.Minute)

			value, err = sessions.Get("a")
			require.NoError(t, err)
			assert.Nil(t, value, "expired")

			value, err = sessions.Get("forever")
			require.NoError(t, err)
			assert.Equal(t, []byte("kept"), value)

			require.NoError(t, sessions.Delete("forever"))
			require.NoError(t, sessions.Delete(""))

			value, err = sessions.Get("forever")
			require.NoError(t, err)
			assert.Nil(t, value)

			value, err = sessions.Get("")
			require.NoError(t, err)
			assert.Nil(t, value)
		})
	}
}

// TestSessionsResetAndExpiry covers Reset deleting every session. It also
// covers Close leaving the database open and maintenance deleting expired
// sessions.
func TestSessionsResetAndExpiry(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			sessions := NewSessions(store)
			sessions.now = func() time.Time { return time.UnixMilli(0) }

			require.NoError(t, sessions.Set("a", []byte("a"), time.Minute))
			require.NoError(t, sessions.Set("b", []byte("b"), 0))
			require.NoError(t, store.Maintain(t.Context(), time.UnixMilli(2*minute),
				Retention{Raw: time.Hour, Rollup: time.Hour}, idle))
			assert.Equal(t, 1, count(t, store, "sessions"), "the expired session is deleted")

			require.NoError(t, sessions.Reset())
			assert.Equal(t, 0, count(t, store, "sessions"))

			require.NoError(t, sessions.Close())
			require.NoError(t, sessions.Set("c", []byte("c"), 0), "the store is still open")
		})
	}
}

// TestSessionsClosed covers a closed database failing every operation.
func TestSessionsClosed(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			sessions := NewSessions(store)
			require.NoError(t, store.db.Close())

			_, err := sessions.Get("a")
			require.Error(t, err)
			require.Error(t, sessions.Set("a", []byte("a"), 0))
			require.Error(t, sessions.Delete("a"))
			require.Error(t, sessions.Reset())
		})
	}
}
