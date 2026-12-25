// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// TestHandoffs covers the handoffs that are due. Each save replaces them. One that
// fails partway leaves them as they were.
func TestHandoffs(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			due, err := store.Handoffs(t.Context())
			require.NoError(t, err)
			assert.Empty(t, due)

			first := []Handoff{
				{Address: "a.example", Server: "r640", GUID: ipmi.GUID{1, 2}}, {Address: "b.example", Server: "r720"},
			}
			second := []Handoff{{Address: "a.example", Server: "r730xd"}, {Address: "c.example", Server: "r620"}}

			for _, saved := range [][]Handoff{first, second} {
				require.NoError(t, store.SaveHandoffs(t.Context(), []Handoff{saved[1], saved[0]}))

				due, err = store.Handoffs(t.Context())
				require.NoError(t, err)
				assert.Equal(t, saved, due)
			}

			require.Error(t, store.SaveHandoffs(t.Context(), []Handoff{first[1], first[1]}))

			due, err = store.Handoffs(t.Context())
			require.NoError(t, err)
			assert.Equal(t, second, due)

			// A stored handoff can lack a GUID.
			require.NoError(t, store.exec(t.Context(), store.db, "UPDATE handoffs SET guid = NULL"))

			due, err = store.Handoffs(t.Context())
			require.NoError(t, err)
			assert.Equal(t, second, due)

			require.NoError(t, store.SaveHandoffs(t.Context(), nil))

			due, err = store.Handoffs(t.Context())
			require.NoError(t, err)
			assert.Empty(t, due)

			require.NoError(t, store.db.Close())
			require.Error(t, store.SaveHandoffs(t.Context(), first))

			_, err = store.Handoffs(t.Context())
			require.Error(t, err)
		})
	}
}
