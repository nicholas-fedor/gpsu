// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestServers covers keeping servers. A server is added once per name. It
// reads back with its sealed password. An update keeps its name and when it
// was added. A server in Vault keeps no sealed password. Removing a server
// that is gone reports it.
func TestServers(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			added := time.UnixMilli(1_800_000_000_000)
			server := &Server{
				Created: added, Updated: added, Name: "r730xd", Settings: `{"host":"idrac.example"}`, KeyID: "k1",
				CreatedBy: "local:admin", UpdatedBy: "local:admin", SealedPassword: []byte{1, 2, 3},
			}

			require.NoError(t, store.CreateServer(t.Context(), server))
			require.ErrorIs(t, store.CreateServer(t.Context(), server), ErrServerExists)

			read, err := store.Server(t.Context(), "r730xd")
			require.NoError(t, err)
			assert.Equal(t, *server, read)

			changed := *server
			changed.Settings, changed.KeyID, changed.SealedPassword = `{"host":"idrac.lan"}`, "", nil
			changed.Updated, changed.UpdatedBy = added.Add(time.Hour), "local:other"
			changed.Created, changed.CreatedBy = time.UnixMilli(0), "ignored"
			require.NoError(t, store.UpdateServer(t.Context(), &changed))

			listed, err := store.Servers(t.Context())
			require.NoError(t, err)
			require.Len(t, listed, 1)
			assert.Equal(t, Server{
				Created: added, Updated: added.Add(time.Hour), Name: "r730xd", Settings: `{"host":"idrac.lan"}`,
				KeyID: "", CreatedBy: "local:admin", UpdatedBy: "local:other", SealedPassword: nil,
			}, listed[0])

			missing := changed
			missing.Name = "r720"
			require.ErrorIs(t, store.UpdateServer(t.Context(), &missing), ErrNotFound)

			require.NoError(t, store.DeleteServer(t.Context(), "r730xd"))
			require.ErrorIs(t, store.DeleteServer(t.Context(), "r730xd"), ErrNotFound)

			_, err = store.Server(t.Context(), "r730xd")
			require.ErrorIs(t, err, ErrNotFound)

			require.NoError(t, store.db.Close())

			_, err = store.Servers(t.Context())
			require.Error(t, err)
		})
	}
}
