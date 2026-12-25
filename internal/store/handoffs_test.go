// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestHandoffs covers a due handoff's life. An address holds one. It is saved,
// replaced, and cleared.
func TestHandoffs(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			due, err := store.Handoffs(t.Context())
			require.NoError(t, err)
			assert.Empty(t, due)

			require.NoError(t, store.SaveHandoff(t.Context(), Handoff{Address: "b.example", Server: "r720"}))
			require.NoError(t, store.SaveHandoff(t.Context(), Handoff{Address: "a.example", Server: "r640"}))
			require.NoError(t, store.SaveHandoff(t.Context(), Handoff{Address: "a.example", Server: "r730xd"}))

			due, err = store.Handoffs(t.Context())
			require.NoError(t, err)
			assert.Equal(t, []Handoff{
				{Address: "a.example", Server: "r730xd"}, {Address: "b.example", Server: "r720"},
			}, due)

			require.NoError(t, store.ClearHandoff(t.Context(), "a.example"))
			require.NoError(t, store.ClearHandoff(t.Context(), "a.example"), "nothing is due there")

			due, err = store.Handoffs(t.Context())
			require.NoError(t, err)
			assert.Equal(t, []Handoff{{Address: "b.example", Server: "r720"}}, due)

			require.NoError(t, store.db.Close())
			require.Error(t, store.SaveHandoff(t.Context(), Handoff{Address: "a.example", Server: "r730xd"}))
			require.Error(t, store.ClearHandoff(t.Context(), "b.example"))

			_, err = store.Handoffs(t.Context())
			require.Error(t, err)
		})
	}
}
