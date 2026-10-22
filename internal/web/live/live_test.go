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

	live := New([]Server{{Name: "r730xd", IntervalSeconds: 10, Observe: true}})

	_, ok := live.Latest("r730xd")
	assert.False(t, ok)

	samples, unsubscribe, ok := live.Subscribe("u")
	require.True(t, ok)

	for i := range subscriberBuffer + 5 {
		live.Record("r730xd", &control.Sample{Time: time.Unix(int64(i), 0), Mode: control.ModeAuto})
	}

	latest, ok := live.Latest("r730xd")
	require.True(t, ok)
	assert.Equal(t, time.Unix(subscriberBuffer+4, 0), latest.Time)
	assert.Len(t, samples, subscriberBuffer, "the stream keeps what fits and drops the rest")

	unsubscribe()
	unsubscribe()

	other, _, ok := live.Subscribe("v")
	require.True(t, ok)

	live.Close()
	live.Close()
	assert.True(t, live.Closed())

	_, open := <-other
	assert.False(t, open, "Close ends every stream")

	_, _, ok = live.Subscribe("v")
	assert.False(t, ok, "no stream starts after Close")
}

// TestLiveDisconnect covers ending one user's streams, leaving others open.
func TestLiveDisconnect(t *testing.T) {
	t.Parallel()

	live := New(nil)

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
