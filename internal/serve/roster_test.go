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
	"github.com/nicholas-fedor/gpsu/internal/forecast"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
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
		forecasts: forecast.New(forecast.Config{
			History: powerHistory{store: past.store}, Servers: servers, Log: logger{}, Now: time.Now,
		}),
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

// TestForecastWiring covers what the forecasts read and who they reach. The
// roster names only the servers whose anticipation runs. The power history
// leaves out samples without a power reading. A forecast for a server that
// left goes nowhere.
func TestForecastWiring(t *testing.T) {
	t.Parallel()

	_, cfg := newFixture(t, "a")

	past, err := openHistory(t.Context(), cfg.Store, logger{}, time.Now, prometheus.NewRegistry(), nil)
	require.NoError(t, err)
	t.Cleanup(func() { past.close(context.WithoutCancel(t.Context())) })

	anticipating := controlOf(t, "a")
	anticipating.Anticipation = control.Anticipation{Trial: control.TrialRecord, Ramp: 4, Lead: time.Minute}

	servers := rosterOf(t, anticipating, controlOf(t, "b"))
	assert.Equal(t, []string{"a"}, servers.Anticipating())

	servers.SetForecast("gone", &forecast.Forecast{Events: nil})

	writing, stop := context.WithCancel(t.Context())
	written := make(chan struct{})

	go func() {
		defer close(written)

		past.writer.Run(writing)
	}()

	t.Cleanup(func() {
		stop()
		<-written
	})

	start := time.Now().Add(-time.Minute).Truncate(time.Second)

	for i, power := range []*dcmi.PowerReading{{Current: 175}, nil, {Current: 215}} {
		past.writer.Record("a", &control.Sample{Time: start.Add(time.Duration(i) * 5 * time.Second), Power: power})
	}

	require.NoError(t, past.writer.Flush(t.Context()))

	readings, err := powerHistory{store: past.store}.Power(t.Context(), "a", start, time.Now())
	require.NoError(t, err)
	assert.Equal(t, []forecast.Reading{
		{Time: start, Watts: 175}, {Time: start.Add(10 * time.Second), Watts: 215},
	}, readings)
}
