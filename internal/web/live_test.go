// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
)

// TestLive covers the live state: the latest sample per server, samples
// passed to a stream, samples dropped for a stream that falls behind, and
// streams ended by Close.
func TestLive(t *testing.T) {
	t.Parallel()

	live := NewLive([]Server{{Name: "r730xd", IntervalSeconds: 10, Observe: true}})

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

// TestSampleOf covers converting a sample: values present only when read,
// errors as text, and the command only in manual mode.
func TestSampleOf(t *testing.T) {
	t.Parallel()

	read := sampleOf("r730xd", &control.Sample{
		Time: time.Unix(0, 0), Mode: control.ModeManual, Sent: true,
		SendErr:  errors.New("refused"),
		Power:    &dcmi.PowerReading{Current: 112, Minimum: 0, Maximum: 0, Average: 0, Period: 0, Active: true},
		Command:  control.Command{Reason: "", Mode: control.ModeManual, Percent: 12, Send: true},
		Decision: control.Decision{Reason: "", ControlTemp: 56, Percent: 11, Handoff: false},
		Temperatures: []control.Temperature{
			{Name: "Temp", Role: control.RoleCPU, Celsius: 40, Number: 14},
		},
		Fans: []control.Fan{{Name: "Fan1", RPM: 3600}},
	})
	require.NotNil(t, read.ControlTemp)
	require.NotNil(t, read.CommandPercent)
	require.NotNil(t, read.PowerWatts)
	assert.Equal(t, uint16(112), *read.PowerWatts)
	assert.Equal(t, "refused", read.SendError)
	assert.Equal(t, []Temperature{{Name: "Temp", Role: control.RoleCPU, Celsius: 40, Number: 14}}, read.Temperatures)
	assert.Equal(t, []Fan{{Name: "Fan1", RPM: 3600}}, read.Fans)

	failed := sampleOf("r730xd", &control.Sample{
		Time: time.Unix(0, 0), Mode: control.ModeAuto, ReadErr: errors.New("timed out"),
		Command: control.Command{Reason: control.ReasonReadFailed, Mode: control.ModeAuto, Percent: 0, Send: true},
	})
	assert.Nil(t, failed.ControlTemp)
	assert.Nil(t, failed.CommandPercent)
	assert.Equal(t, "timed out", failed.ReadError)
	assert.Equal(t, control.ReasonReadFailed, failed.Reason)
}

// TestLiveDisconnect covers ending one user's streams, leaving others open.
func TestLiveDisconnect(t *testing.T) {
	t.Parallel()

	live := NewLive(nil)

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
