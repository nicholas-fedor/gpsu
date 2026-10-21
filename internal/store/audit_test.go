// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAudit covers appending events and reading the newest first, limited.
func TestAudit(t *testing.T) {
	t.Parallel()

	store, _ := openTemp(t)
	start := Event{Time: time.UnixMilli(1000), Actor: ActorDaemon, Action: ActionStart, Server: "", Detail: "1 server"}
	stop := Event{Time: time.UnixMilli(2000), Actor: ActorDaemon, Action: ActionStop, Server: "", Detail: ""}

	require.NoError(t, store.Audit(t.Context(), start))
	require.NoError(t, store.Audit(t.Context(), stop))

	events, err := store.Events(t.Context(), 10)
	require.NoError(t, err)
	assert.Equal(t, []Event{stop, start}, events)

	events, err = store.Events(t.Context(), 1)
	require.NoError(t, err)
	assert.Equal(t, []Event{stop}, events)
}

// TestAuditClosed covers a closed database failing both ways.
func TestAuditClosed(t *testing.T) {
	t.Parallel()

	store, _ := openTemp(t)
	require.NoError(t, store.db.Close())

	require.Error(t, store.Audit(t.Context(), Event{}))

	_, err := store.Events(t.Context(), 1)
	require.Error(t, err)
}
