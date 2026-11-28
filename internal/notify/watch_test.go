// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// events keeps the events a watch sends.
type events []Event

// Notify keeps an event.
//
// Parameters:
//   - event: the event.
func (e *events) Notify(event Event) { *e = append(*e, event) }

// ticker builds a server's samples ten seconds apart.
type ticker struct {
	// at is the next sample's time.
	at time.Time
}

// next returns the next sample. A reason other than "" or a failed read is
// the policy's decision to hand off.
//
// Parameters:
//   - mode: the mode in effect.
//   - reason: why.
//   - readErr: the read failure, or nil.
//
// Returns:
//   - *control.Sample: the sample.
func (k *ticker) next(mode control.Mode, reason control.Reason, readErr error) *control.Sample {
	k.at = k.at.Add(10 * time.Second)

	decided := reason != "" && reason != control.ReasonReadFailed && reason != control.ReasonOverride

	return &control.Sample{
		Time: k.at, ReadErr: readErr, Mode: mode, Sent: true,
		Decision: control.Decision{ControlTemp: 76.5, Reason: reason, Handoff: decided},
		Command:  control.Command{Mode: mode, Reason: reason},
	}
}

// watchOf returns a watch that keeps its events and links to each server.
//
// Returns:
//   - *Watch: the watch.
//   - *events: its events.
func watchOf() (*Watch, *events) {
	sent := &events{}

	return NewWatch(sent, func(server string) string { return "https://gpsu.example/servers/" + server }), sent
}

// TestWatchHandoff covers a handoff to the iDRAC for temperature. It is
// reported at once as critical. It is reported only once. The return to the
// curve is reported with how long the handoff lasted.
func TestWatchHandoff(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	watch.Record("r730xd", clock.next(control.ModeManual, "", nil))
	watch.Record("r730xd", clock.next(control.ModeAuto, control.ReasonControlTemp, nil))
	watch.Record("r730xd", clock.next(control.ModeAuto, control.ReasonControlTemp, nil))

	for range 17 {
		watch.Record("r730xd", clock.next(control.ModeAuto, "", nil))
	}

	watch.Record("r730xd", clock.next(control.ModeManual, "", nil))

	require.Len(t, *sent, 2)
	assert.Equal(t, SeverityCritical, (*sent)[0].Severity)
	assert.Equal(t, "r730xd handed fan control to the iDRAC", (*sent)[0].Title)
	assert.Contains(t, (*sent)[0].Message, "the control temperature reached its limit")
	assert.Contains(t, (*sent)[0].Message, "76.5 °C")
	assert.Equal(t, "https://gpsu.example/servers/r730xd", (*sent)[0].Link)

	assert.Equal(t, SeverityInfo, (*sent)[1].Severity)
	assert.Equal(t, "r730xd is back on its curve", (*sent)[1].Title)
	assert.Contains(t, (*sent)[1].Message, "After 3m 10s under the iDRAC")
}

// TestWatchPassive covers a server in passive mode. A handoff gpsu would
// have made is a warning that says so.
func TestWatchPassive(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	for _, sample := range []*control.Sample{
		clock.next(control.ModeAuto, control.ReasonInlet, nil), clock.next(control.ModeManual, "", nil),
	} {
		sample.Passive = true
		watch.Record("r730xd", sample)
	}

	require.Len(t, *sent, 2)
	assert.Equal(t, SeverityWarning, (*sent)[0].Severity)
	assert.Equal(t, "r730xd would hand fan control to the iDRAC", (*sent)[0].Title)
	assert.Contains(t, (*sent)[0].Message, "Passive mode sent no command.")
	assert.Equal(t, "r730xd would be back on its curve", (*sent)[1].Title)
}

// TestWatchMaximum covers the fans at their maximum for a temperature at its
// limit. It is reported at once as critical and only once. The return to the
// curve says how long the maximum lasted.
func TestWatchMaximum(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	watch.Record("r730xd", clock.next(control.ModeManual, control.ReasonControlTemp, nil))
	watch.Record("r730xd", clock.next(control.ModeManual, control.ReasonControlTemp, nil))

	held := clock.next(control.ModeManual, "", nil)
	held.Command.Reason = control.ReasonControlTemp
	watch.Record("r730xd", held)
	watch.Record("r730xd", clock.next(control.ModeManual, "", nil))

	require.Len(t, *sent, 2)
	assert.Equal(t, SeverityCritical, (*sent)[0].Severity)
	assert.Equal(t, "r730xd runs its fans at the maximum speed", (*sent)[0].Title)
	assert.Contains(t, (*sent)[0].Message, "the control temperature reached its limit")
	assert.Equal(t, "r730xd is back on its curve", (*sent)[1].Title)
	assert.Contains(t, (*sent)[1].Message, "After 30s at the maximum speed")
}

// TestWatchMaximumHandsOff covers a temperature that keeps rising at the
// maximum. The handoff is reported after the maximum. In passive mode the
// maximum is a warning.
func TestWatchMaximumHandsOff(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	for _, sample := range []*control.Sample{
		clock.next(control.ModeManual, control.ReasonExhaust, nil),
		clock.next(control.ModeAuto, control.ReasonExhaust, nil),
		clock.next(control.ModeAuto, control.ReasonExhaust, nil),
		clock.next(control.ModeManual, "", nil),
	} {
		sample.Passive = true
		watch.Record("r730xd", sample)
	}

	require.Len(t, *sent, 3)
	assert.Equal(t, SeverityWarning, (*sent)[0].Severity)
	assert.Equal(t, "r730xd would run its fans at the maximum speed", (*sent)[0].Title)
	assert.Contains(t, (*sent)[0].Message, "Passive mode sent no command.")
	assert.Equal(t, "r730xd would hand fan control to the iDRAC", (*sent)[1].Title)
	assert.Contains(t, (*sent)[2].Message, "After 20s under the iDRAC")
}

// TestWatchUnreadable covers sensors that fail to read. One failure is a
// blip and is not reported. Two in a row are. The recovery waits for three
// good reads.
func TestWatchUnreadable(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}
	failure := errors.New("no response from BMC")

	watch.Record("r730xd", clock.next(control.ModeAuto, control.ReasonReadFailed, failure))
	watch.Record("r730xd", clock.next(control.ModeManual, "", nil))
	assert.Empty(t, *sent, "one failure is a blip")

	for range 3 {
		watch.Record("r730xd", clock.next(control.ModeAuto, control.ReasonReadFailed, failure))
	}

	require.Len(t, *sent, 1)
	assert.Equal(t, SeverityWarning, (*sent)[0].Severity)
	assert.Equal(t, "r730xd's sensors cannot be read", (*sent)[0].Title)
	assert.Contains(t, (*sent)[0].Message, "no response from BMC")

	for range 2 {
		watch.Record("r730xd", clock.next(control.ModeManual, "", nil))
	}

	assert.Len(t, *sent, 1, "two good reads are not yet a recovery")

	watch.Record("r730xd", clock.next(control.ModeManual, "", nil))

	require.Len(t, *sent, 2)
	assert.Equal(t, "r730xd's sensors read again", (*sent)[1].Title)
	assert.Equal(t, "After 50s.", (*sent)[1].Message)
}

// TestWatchOverride covers an override that hands control to the iDRAC.
// It is the user's choice. It is not reported.
func TestWatchOverride(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	sample := clock.next(control.ModeAuto, control.ReasonOverride, nil)
	sample.Override = &control.Override{}
	watch.Record("r730xd", sample)

	assert.Empty(t, *sent)
}

// TestSpan covers describing lengths of time.
func TestSpan(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "45s", span(45*time.Second))
	assert.Equal(t, "7m 3s", span(7*time.Minute+3*time.Second))
	assert.Equal(t, "2h 5m", span(2*time.Hour+5*time.Minute+30*time.Second))
}

// TestReasonText covers each reason's description.
func TestReasonText(t *testing.T) {
	t.Parallel()

	for _, reason := range []control.Reason{
		control.ReasonControlTemp, control.ReasonInlet, control.ReasonExhaust, control.ReasonNoCPU,
		control.ReasonNoInlet,
	} {
		assert.NotEqual(t, string(reason), reasonText(reason), "%+v", reason)
	}

	assert.Equal(t, "other", reasonText("other"))
}

// TestWatchSilence covers a control loop that stops ticking. No sample shows
// that. Check reports it once after three intervals. The next tick is its
// recovery. A server that never ticks is reported too.
func TestWatchSilence(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	start := time.Unix(0, 0)
	clock := &ticker{at: start}

	watch.Expect("r730xd", 10*time.Second, start)
	watch.Expect("other", 10*time.Second, start)
	watch.Record("r730xd", clock.next(control.ModeManual, "", nil))

	watch.Check(start.Add(30 * time.Second))
	assert.Empty(t, *sent, "three intervals is not yet too long")

	watch.Check(start.Add(45 * time.Second))
	watch.Check(start.Add(60 * time.Second))

	require.Len(t, *sent, 2)

	titles := []string{(*sent)[0].Title, (*sent)[1].Title}
	assert.ElementsMatch(t, []string{"r730xd's control loop stopped", "other's control loop stopped"}, titles)
	assert.Equal(t, SeverityCritical, (*sent)[0].Severity)

	clock.at = start.Add(2 * time.Minute)
	watch.Record("r730xd", clock.next(control.ModeManual, "", nil))
	assert.Len(t, *sent, 2, "a tick after the silence is not yet on time")

	for range 2 {
		watch.Record("r730xd", clock.next(control.ModeManual, "", nil))
	}

	assert.Len(t, *sent, 2, "two ticks on time are not yet a recovery")

	watch.Record("r730xd", clock.next(control.ModeManual, "", nil))

	require.Len(t, *sent, 3)
	assert.Equal(t, "r730xd's control loop runs again", (*sent)[2].Title)
	assert.Equal(t, "After 2m 30s.", (*sent)[2].Message)
}

// TestWatchSlowOutage covers the outage of 2026-11-11. The network to the
// iDRAC and its DNS went down. Each reading then waited on DNS timeouts and
// came 20 to 40 s apart. The reads failed, and so did each handback. The
// silence is reported once and the failed reads once. Each clears once,
// after the server reads on time again. Neither alert alternates with its
// recovery while the readings stay slow.
func TestWatchSlowOutage(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	now := time.Unix(0, 0)
	readErr := errors.New("lanplus: no response from BMC")
	sendErr := errors.New("set automatic fan control: lanplus: no response from BMC")

	watch.Expect("r730xd", 5*time.Second, now)

	// tick waits gap with a check every 5 s, then records one reading.
	tick := func(gap time.Duration, failed bool) {
		for waited := 5 * time.Second; waited < gap; waited += 5 * time.Second {
			watch.Check(now.Add(waited))
		}

		now = now.Add(gap)
		sample := &control.Sample{
			Time: now, Mode: control.ModeManual, Sent: true,
			Command: control.Command{Mode: control.ModeManual, Percent: 10, Send: true},
		}

		if failed {
			sample.ReadErr, sample.SendErr, sample.Sent = readErr, sendErr, false
			sample.Command = control.Command{Mode: control.ModeAuto, Reason: control.ReasonReadFailed, Send: true}
		}

		watch.Record("r730xd", sample)
	}

	for range 12 {
		tick(5*time.Second, false)
	}

	for _, gap := range []int{21, 38, 22, 35, 24, 40, 20, 33, 36, 22} {
		tick(time.Duration(gap)*time.Second, true)
	}

	for range 12 {
		tick(5*time.Second, false)
	}

	titles := make([]string, 0, len(*sent))
	for _, event := range *sent {
		titles = append(titles, event.Title)
	}

	assert.Equal(t, []string{
		"r730xd's control loop stopped",
		"r730xd cannot be read or handed back to the iDRAC",
		"r730xd's control loop runs again",
		"r730xd's sensors read again",
	}, titles)
	assert.Contains(t, (*sent)[1].Message, "The fans stay at 10% until it can.")
}

// TestWatchOverrideExpired covers an override that runs out. It is reported
// with who set it. One cleared before its expiry is not.
func TestWatchOverrideExpired(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	fixed := &control.Override{Expires: time.Unix(25, 0), Actor: "Sam", Kind: control.OverrideFixed, Percent: 40}
	cleared := &control.Override{Expires: time.Unix(1000, 0), Actor: "Sam", Kind: control.OverrideAuto, Percent: 0}

	for _, override := range []*control.Override{fixed, fixed, nil, cleared, nil} {
		sample := clock.next(control.ModeManual, "", nil)
		sample.Override = override
		watch.Record("r730xd", sample)
	}

	require.Len(t, *sent, 1)
	assert.Equal(t, "r730xd's override expired", (*sent)[0].Title)
	assert.Equal(t, "The fixed speed of 40% set by Sam ended. The curve is back in control.", (*sent)[0].Message)
	assert.Equal(t, SeverityInfo, (*sent)[0].Severity)
}

// TestFailureEvents covers the events gpsu sends for a failed backup and a
// failed handback when it stops.
func TestFailureEvents(t *testing.T) {
	t.Parallel()

	now := time.Unix(0, 0)
	failure := errors.New("disk full")

	backup := BackupFailed(failure, now)
	assert.Equal(t, SeverityWarning, backup.Severity)
	assert.Contains(t, backup.Message, "disk full")

	handback := NotHandedBack("r730xd", failure, now)
	assert.Equal(t, SeverityCritical, handback.Severity)
	assert.Equal(t, "r730xd's fans were not handed back to the iDRAC", handback.Title)
	assert.Contains(t, handback.Message, "gpsu handoff")
}

// TestWatchForget covers a server that left. It is never reported silent.
func TestWatchForget(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	start := time.Unix(0, 0)

	watch.Expect("r730xd", 10*time.Second, start)
	watch.Forget("r730xd")
	watch.Check(start.Add(time.Hour))

	assert.Empty(t, *sent)
}
