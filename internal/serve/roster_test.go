// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/fleet"
	"github.com/nicholas-fedor/gpsu/internal/forecast"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/metrics"
	"github.com/nicholas-fedor/gpsu/internal/notify"
	notifyMocks "github.com/nicholas-fedor/gpsu/internal/notify/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
)

// TestMembers covers keeping per-server state in step with the fleet. A
// server that joins shows in the live state and the tracker. Its stored
// override is restored. A handoff that is due shows in the live state. Its changes
// reach the store and each open page. A server that leaves is dropped from both.
func TestMembers(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")

	past, err := openHistory(t.Context(), cfg.Store, logger{}, time.Now, prometheus.NewRegistry(), nil)
	require.NoError(t, err)
	t.Cleanup(func() { past.close(context.WithoutCancel(t.Context())) })

	require.NoError(t, past.store.SaveOverride(t.Context(), "a", &control.Override{
		Expires: time.Now().Add(time.Hour), Actor: "admin", Kind: control.OverrideFixed, Percent: 40,
	}))

	passive := controlOf(t, "a")
	passive.Passive = true

	registry := prometheus.NewRegistry()
	held := fix.service.serversOf(&cfg, past, nil, nil)
	hub := live.New(nil, held.running.HandoffDue)
	held.running.fleet = rosterOf(t, passive).fleet

	observer := &members{
		serverState: held, ctx: t.Context(), log: logger{}, now: time.Now, watch: nil,
		meters: metrics.New(registry), ipmi: metrics.NewInstruments(registry), hub: hub,
	}
	joined := &fleet.Spec{Session: lanplus.Config{Address: "a.example"}, Control: passive}

	observer.Joined(joined)

	const lastSuccess = "gpsu_last_control_success_timestamp_seconds"

	series, err := testutil.GatherAndCount(registry, lastSuccess)
	require.NoError(t, err)
	assert.Equal(t, 1, series, "an alert covers the server before its first tick")

	_, ok := hub.Server("a")
	assert.True(t, ok)
	assert.Equal(t, []string{"a"}, held.tracker.Stale())

	controller, ok := held.running.Controller("a")
	require.True(t, ok)
	require.NotNil(t, controller.Override())
	assert.InDelta(t, 40, controller.Override().Percent, 0)

	hub.Record("a", &control.Sample{Time: time.Unix(1, 0)})

	samples, unsubscribe, ok := hub.Subscribe("u")
	require.True(t, ok)
	t.Cleanup(unsubscribe)

	<-samples

	require.NoError(t, held.running.fleet.ResumeHandoff("a", "a.example", ipmi.GUID{}))
	observer.HandoffChanged([]string{"a"})
	assert.Len(t, samples, 1)
	assert.Len(t, held.handoffs.changed, 1, "the store takes the change")

	listed, ok := hub.Server("a")
	require.True(t, ok)
	assert.True(t, listed.HandoffDue)

	observer.Left("a")
	observer.Joined(joined)

	listed, ok = hub.Server("a")
	require.True(t, ok)
	assert.True(t, listed.HandoffDue, "a restarted server's handoff is still due")

	require.NoError(t, held.running.fleet.Replace(&fleet.Spec{Session: joined.Session, Control: controlOf(t, "a")}))
	hub.Record("a", &control.Sample{Time: time.Unix(2, 0)})

	before := len(samples)

	observer.HandoffChanged([]string{"a"})
	assert.Len(t, samples, before+1)

	listed, ok = hub.Server("a")
	require.True(t, ok)
	assert.False(t, listed.HandoffDue)

	observer.Left("a")

	_, ok = hub.Server("a")
	assert.False(t, ok)
	assert.Empty(t, held.tracker.Stale())

	series, err = testutil.GatherAndCount(registry, lastSuccess)
	require.NoError(t, err)
	assert.Zero(t, series)
}

// TestHandoffLost covers an iDRAC whose address another one took over. A warning in the
// log and a notification name it. Without notifications the warning remains.
func TestHandoffLost(t *testing.T) {
	t.Parallel()

	log, sink := &warnings{}, notifyMocks.NewMockSink(t)
	sink.EXPECT().Notify(mock.MatchedBy(func(event notify.Event) bool { return event.Server == "a" })).Once()

	observer := &members{
		serverState: nil, ctx: t.Context(), log: log, now: time.Now, watch: notify.NewWatch(sink, func(string) string { return "" }),
		meters: nil, ipmi: nil, hub: nil,
	}

	observer.HandoffLost("a", "a.example")

	observer.watch = nil
	observer.HandoffLost("a", "a.example")

	assert.Equal(t, []string{"a.example", "a.example"}, log.named())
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
