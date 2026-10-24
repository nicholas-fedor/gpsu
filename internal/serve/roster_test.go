// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/fleet"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/metrics"
	"github.com/nicholas-fedor/gpsu/internal/status"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
)

// TestMembers covers keeping per-server state in step with the fleet. A
// server that joins shows in the live state and the tracker. Its stored
// override is restored. A server that leaves is dropped from both.
func TestMembers(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")

	past, err := openHistory(t.Context(), cfg.Store, logger{}, time.Now, prometheus.NewRegistry(), nil)
	require.NoError(t, err)
	t.Cleanup(func() { past.close(context.WithoutCancel(t.Context())) })

	require.NoError(t, past.store.SaveOverride(t.Context(), "a", &control.Override{
		Expires: time.Now().Add(time.Hour), Actor: "admin", Kind: control.OverrideFixed, Percent: 40,
	}))

	servers := rosterOf(t, controlOf(t, "a"))
	registry := prometheus.NewRegistry()
	tracker, hub := status.NewTracker(time.Now), live.New(nil)
	observer := &members{
		ctx: t.Context(), log: logger{}, now: time.Now, tracker: tracker, watch: nil,
		meters: metrics.New(registry), ipmi: metrics.NewInstruments(registry), hub: hub,
		chosen: fix.service.curves(past, servers),
		book:   &overrideBook{store: past.store, now: time.Now, servers: servers},
	}

	observer.Joined(&fleet.Spec{Session: lanplus.Config{Address: "a"}, Control: controlOf(t, "a")})

	_, ok := hub.Server("a")
	assert.True(t, ok)
	assert.Equal(t, []string{"a"}, tracker.Stale())

	controller, ok := servers.Controller("a")
	require.True(t, ok)
	require.NotNil(t, controller.Override())
	assert.InDelta(t, 40, controller.Override().Percent, 0)

	observer.Left("a")

	_, ok = hub.Server("a")
	assert.False(t, ok)
	assert.Empty(t, tracker.Stale())
}
