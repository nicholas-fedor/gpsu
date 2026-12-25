// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package live

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// TestLive covers the live state. It keeps the latest sample per server and
// passes samples to a stream. It drops samples for a stream that falls behind.
// Close ends the streams.
func TestLive(t *testing.T) {
	t.Parallel()

	live := New([]Server{{Name: "r730xd", IntervalSeconds: 10, Passive: true}}, nil)

	assert.Nil(t, live.Latest("r730xd"))

	samples, unsubscribe, ok := live.Subscribe("u")
	require.True(t, ok)

	for i := range subscriberBuffer + 5 {
		live.Record("r730xd", &control.Sample{Time: time.Unix(int64(i), 0), Mode: control.ModeAuto})
	}

	latest := live.Latest("r730xd")
	require.NotNil(t, latest)
	assert.Equal(t, time.Unix(subscriberBuffer+4, 0), latest.Time)
	assert.Len(t, samples, subscriberBuffer, "the stream keeps what fits and drops the rest")

	unsubscribe()
	unsubscribe()

	other, _, ok := live.Subscribe("v")
	require.True(t, ok)
	require.Len(t, other, 1, "a new stream starts with the latest sample")
	<-other

	live.Close()
	live.Close()
	assert.True(t, live.Closed())

	_, open := <-other
	assert.False(t, open, "Close ends every stream")

	_, _, ok = live.Subscribe("v")
	assert.False(t, ok, "no stream starts after Close")
}

// TestLiveDisconnect covers ending one user's streams. Other users' streams
// stay open.
func TestLiveDisconnect(t *testing.T) {
	t.Parallel()

	live := New(nil, nil)

	mine, _, ok := live.Subscribe("u")
	require.True(t, ok)

	theirs, unsubscribe, ok := live.Subscribe("v")
	require.True(t, ok)

	live.Disconnect("u")

	_, open := <-mine
	assert.False(t, open)

	live.Record("r730xd", &control.Sample{Time: time.Unix(0, 0), Mode: control.ModeAuto})
	assert.Len(t, theirs, 1)

	unsubscribe()
}

// TestLiveSubscribeCatchesUp covers a stream that starts after the servers
// ticked. It gets each server's latest sample first in configuration order.
// A server that has not ticked yet sends nothing.
func TestLiveSubscribeCatchesUp(t *testing.T) {
	t.Parallel()

	live := New([]Server{
		{Name: "r730xd", IntervalSeconds: 10, Passive: false},
		{Name: "r720", IntervalSeconds: 10, Passive: false},
		{Name: "idle", IntervalSeconds: 10, Passive: false},
	}, nil)

	live.Record("r720", &control.Sample{Time: time.Unix(1, 0), Mode: control.ModeAuto})
	live.Record("r730xd", &control.Sample{Time: time.Unix(1, 0), Mode: control.ModeAuto})
	live.Record("r730xd", &control.Sample{Time: time.Unix(2, 0), Mode: control.ModeManual})

	samples, unsubscribe, ok := live.Subscribe("u")
	require.True(t, ok)
	t.Cleanup(unsubscribe)

	require.Len(t, samples, 2)

	first := <-samples
	assert.Equal(t, "r730xd", first.Server)
	assert.Equal(t, time.Unix(2, 0), first.Time, "the latest sample, not an older one")

	second := <-samples
	assert.Equal(t, "r720", second.Server)
}

// TestLiveRefresh covers something beside a server's samples that changed. Every
// stream gets the server's latest sample again. A server without a sample sends
// nothing.
func TestLiveRefresh(t *testing.T) {
	t.Parallel()

	live := New([]Server{{Name: "idle"}, {Name: "r730xd"}}, nil)
	live.Record("r730xd", &control.Sample{Time: time.Unix(1, 0), Mode: control.ModeAuto})

	samples, unsubscribe, ok := live.Subscribe("u")
	require.True(t, ok)
	t.Cleanup(unsubscribe)

	first := <-samples

	live.Refresh("idle")
	assert.Empty(t, samples)

	live.Refresh("r730xd")
	require.Len(t, samples, 1)
	assert.Equal(t, first, <-samples)
}

// TestLiveJoinLeave covers servers that join and leave while gpsu runs. They
// stay in name order. A server that joins again replaces itself. A server
// that leaves takes its latest sample with it. Each server shows whether its
// handoff is due now.
func TestLiveJoinLeave(t *testing.T) {
	t.Parallel()

	due := ""
	live := New(nil, func(name string) bool { return name == due })
	live.Join(Server{Name: "r730xd", IntervalSeconds: 5, Passive: false})
	live.Join(Server{Name: "r720", IntervalSeconds: 5, Passive: false})
	live.Join(Server{Name: "r730xd", IntervalSeconds: 10, Passive: true})

	assert.Equal(t, []Server{
		{Name: "r720", IntervalSeconds: 5, Passive: false}, {Name: "r730xd", IntervalSeconds: 10, Passive: true},
	}, live.Servers())

	due = "r730xd"

	assert.Equal(t, []Server{
		{Name: "r720", IntervalSeconds: 5, Passive: false},
		{Name: "r730xd", IntervalSeconds: 10, Passive: true, HandoffDue: true},
	}, live.Servers())

	listed, ok := live.Server("r730xd")
	require.True(t, ok)
	assert.True(t, listed.HandoffDue)

	listed, ok = live.Server("r720")
	require.True(t, ok)
	assert.False(t, listed.HandoffDue)

	live.Record("r720", &control.Sample{Time: time.Unix(1, 0), Mode: control.ModeAuto})
	live.Leave("r720")

	_, ok = live.Server("r720")
	assert.False(t, ok)

	assert.Nil(t, live.Latest("r720"))
	assert.Len(t, live.Servers(), 1)
}

// TestAverageRPM covers the fans' average speed. Without fans there is none.
func TestAverageRPM(t *testing.T) {
	t.Parallel()

	rpm, ok := AverageRPM([]Fan{{Name: "Fan1", RPM: 3000}, {Name: "Fan2", RPM: 3600}})
	assert.True(t, ok)
	assert.InDelta(t, 3300, rpm, 0)

	_, ok = AverageRPM(nil)
	assert.False(t, ok)
}
