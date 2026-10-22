// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestControlTicks covers the ticks learning reads. A tick counts while
// gpsu set the fans. A failed read does not count. Observe mode and a tick
// without power do not count either. Another server's tick never shows.
func TestControlTicks(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			observed, unpowered := manualSample(3*minute), manualSample(4*minute)
			observed.Observe, unpowered.Power = true, nil

			store := storeOf(t, database)
			insert(t, store,
				rowOf("r730xd", manualSample(1*minute)), rowOf("r730xd", failedSample(2*minute)),
				rowOf("r730xd", observed), rowOf("r730xd", unpowered), rowOf("r720", manualSample(1*minute)),
				rowOf("r730xd", manualSample(9*minute)),
			)

			ticks, err := store.ControlTicks(t.Context(), Span{
				Server: "r730xd", From: time.UnixMilli(0), To: time.UnixMilli(9 * minute), Limit: 0,
			})
			require.NoError(t, err)
			assert.Equal(t, []Tick{{
				Time: time.UnixMilli(1 * minute), CPUMax: 42, Inlet: 22, PowerWatts: 112, ControlTemp: 56,
				CommandPercent: 12,
			}}, ticks)

			require.NoError(t, store.db.Close())

			_, err = store.ControlTicks(t.Context(), Span{Server: "r730xd", To: time.UnixMilli(minute)})
			require.Error(t, err)
		})
	}
}
