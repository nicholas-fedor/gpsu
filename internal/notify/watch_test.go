// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/fleet"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
)

// curvePercent is the speed the tests' curve sets.
const curvePercent = 11

// errSilentBMC is a request an iDRAC did not answer.
var errSilentBMC = fmt.Errorf("reserve SDR repository: %w", lanplus.ErrTimeout)

// events keeps the events a watch sends.
type events []Event

// Notify keeps an event.
//
// Parameters:
//   - event: the event.
func (e *events) Notify(event Event) { *e = append(*e, event) }

// titles returns the events' titles after their severities.
//
// Returns:
//   - []string: the titles such as "info: gpsu started".
func (e *events) titles() []string {
	titles := make([]string, 0, len(*e))
	for _, event := range *e {
		titles = append(titles, event.Severity.String()+": "+event.Title)
	}

	return titles
}

// ticker builds a server's samples ten seconds apart.
type ticker struct {
	// at is the next sample's time.
	at time.Time
}

// follows returns a sample that follows the curve.
//
// Returns:
//   - *control.Sample: the sample.
func (k *ticker) follows() *control.Sample {
	k.at = k.at.Add(10 * time.Second)

	return &control.Sample{
		Time: k.at, Mode: control.ModeManual, Percent: curvePercent, Sent: true,
		Decision: control.Decision{ControlTemp: 56, Percent: curvePercent},
		Readings: control.Readings{Inlet: 24, Exhaust: 35, HasInlet: true, HasExhaust: true},
		Command:  control.Command{Mode: control.ModeManual, Percent: curvePercent},
	}
}

// hot returns a sample with the inlet at 39 °C. Its limit is 38 °C.
//
// Parameters:
//   - mode: the mode gpsu asks for. The maximum speed is 80%.
//
// Returns:
//   - *control.Sample: the sample. Its command is in effect.
func (k *ticker) hot(mode control.Mode) *control.Sample {
	sample := k.follows()

	sample.Decision = control.Decision{
		Reason: control.ReasonInlet, ControlTemp: 56, Temp: 39, Limit: 38, Percent: 0, Handoff: true,
	}
	sample.Command = control.Command{Reason: control.ReasonInlet, Mode: mode}

	if mode == control.ModeManual {
		sample.Command.Percent = 80
	}

	sample.Mode, sample.Percent = mode, sample.Command.Percent

	return sample
}

// unread returns a sample whose read failed. gpsu handed off to the iDRAC.
//
// Returns:
//   - *control.Sample: the sample. Its command is in effect.
func (k *ticker) unread() *control.Sample {
	sample := k.follows()

	sample.ReadErr, sample.Decision = errSilentBMC, control.Decision{}
	sample.Command = control.Command{Reason: control.ReasonReadFailed, Mode: control.ModeAuto}
	sample.Mode, sample.Percent = control.ModeAuto, 0

	return sample
}

// unsent makes a sample's command fail. The last speed the iDRAC confirmed is
// the curve's.
//
// Parameters:
//   - sample: the sample.
//
// Returns:
//   - *control.Sample: the same sample.
func unsent(sample *control.Sample) *control.Sample {
	sample.SendErr, sample.Sent = errSilentBMC, false
	sample.Mode, sample.Percent, sample.Unsettled = control.ModeManual, curvePercent, true

	return sample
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

// record records samples of the server r730xd in order.
//
// Parameters:
//   - watch: the watch.
//   - samples: the samples.
func record(watch *Watch, samples ...*control.Sample) {
	for _, sample := range samples {
		watch.Record("r730xd", sample)
	}
}

// TestWatchHandoff covers a handoff to the iDRAC for temperature. It is
// reported at once as critical. It is reported only once. The return to the
// curve is reported once the hold after the handoff ends.
func TestWatchHandoff(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	record(watch, clock.follows(), clock.hot(control.ModeAuto), clock.hot(control.ModeAuto))

	for range 17 {
		held := clock.hot(control.ModeAuto)
		held.Decision = control.Decision{ControlTemp: 56, Percent: curvePercent}
		record(watch, held)
	}

	record(watch, clock.follows())

	assert.Equal(t, []string{"critical: r730xd handed off to the iDRAC", "info: r730xd is back on its curve"},
		sent.titles())
	assert.Equal(t, "https://gpsu.example/servers/r730xd", (*sent)[0].Link)
	assert.Contains(t, (*sent)[1].Message, "The iDRAC ran the fans for 3m 10s.")
}

// TestWatchMaximum covers the fans at their maximum for a temperature at its
// limit. It is reported at once as critical and only once. A temperature
// that keeps rising hands off. The handoff is reported too.
func TestWatchMaximum(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	record(watch, clock.hot(control.ModeManual), clock.hot(control.ModeManual), clock.follows(),
		clock.hot(control.ModeManual), clock.hot(control.ModeAuto), clock.hot(control.ModeAuto), clock.follows())

	assert.Equal(t, []string{
		"critical: r730xd is too hot", "info: r730xd is back on its curve",
		"critical: r730xd is too hot", "critical: r730xd handed off to the iDRAC", "info: r730xd is back on its curve",
	}, sent.titles())
	assert.Contains(t, (*sent)[1].Message, "The fans ran at their maximum for 20s.")
	assert.Contains(t, (*sent)[4].Message, "The iDRAC ran the fans for 20s.")
}

// TestWatchMaximumReadFails covers a failed read while the fans run at their
// maximum. The read hands off. The next notices must not say that the
// temperature kept rising or that the fans still ran at their maximum.
func TestWatchMaximumReadFails(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	record(watch, clock.hot(control.ModeManual), clock.unread(), clock.hot(control.ModeAuto), clock.follows())

	require.Equal(t, []string{
		"critical: r730xd is too hot", "critical: r730xd handed off to the iDRAC", "info: r730xd is back on its curve",
	}, sent.titles())
	assert.NotContains(t, (*sent)[1].Message, "kept rising")

	record(watch, clock.hot(control.ModeManual), clock.hot(control.ModeManual), clock.unread(), clock.follows())

	require.Len(t, *sent, 5)
	assert.Contains(t, (*sent)[4].Message, "The iDRAC ran the fans for 10s.")
}

// TestWatchPassive covers a server in passive mode. What gpsu would have
// done is a warning.
func TestWatchPassive(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	for _, sample := range []*control.Sample{
		clock.hot(control.ModeManual), clock.hot(control.ModeAuto), clock.follows(), clock.unread(), clock.unread(),
	} {
		sample.Passive = true
		record(watch, sample)
	}

	assert.Equal(t, []string{
		"warning: r730xd is too hot", "warning: r730xd would hand off to the iDRAC",
		"info: r730xd would be back on its curve", "warning: gpsu can't read r730xd",
	}, sent.titles())
}

// TestWatchStuck covers a hot server whose fans ignore gpsu. The alert says
// they are stuck instead of claiming the maximum speed. It is sent once. The
// maximum speed is reported when it takes effect. The recovery counts from
// then.
func TestWatchStuck(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	record(watch, clock.follows(), unsent(clock.hot(control.ModeManual)), unsent(clock.hot(control.ModeManual)),
		clock.hot(control.ModeManual), clock.hot(control.ModeManual), clock.follows())

	assert.Equal(t, []string{
		"critical: r730xd is too hot and its fans are stuck at 11%", "warning: r730xd's fans are no longer stuck",
		"info: r730xd is back on its curve",
	}, sent.titles())
	assert.Contains(t, (*sent)[1].Message, "r730xd's fans were stuck at 11% for 20s. They run at 80% now.")
	assert.Contains(t, (*sent)[2].Message, "The fans ran at their maximum for 20s.")
}

// TestWatchStuckHandsOff covers stuck fans whose next command that works is
// a handoff. One notice says both.
func TestWatchStuckHandsOff(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	record(watch, unsent(clock.hot(control.ModeManual)), clock.hot(control.ModeAuto), clock.hot(control.ModeAuto))

	assert.Equal(t, []string{
		"critical: r730xd is too hot and its fans are stuck at 11%", "critical: r730xd handed off to the iDRAC",
	}, sent.titles())
	assert.Contains(t, (*sent)[1].Message, "r730xd's fans were stuck at 11% for 10s.")
}

// TestWatchStuckUnproven covers a command for the speed the fans are stuck
// at. The fans count as stuck until the iDRAC takes it.
func TestWatchStuckUnproven(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	// failed returns a sample whose command failed after the maximum speed was
	// confirmed.
	failed := func(mode control.Mode) *control.Sample {
		return changed(unsent(clock.hot(mode)), func(sample *control.Sample) { sample.Percent = 80 })
	}

	record(watch, clock.hot(control.ModeManual), failed(control.ModeAuto), failed(control.ModeManual),
		failed(control.ModeManual))
	assert.Equal(t, []string{
		"critical: r730xd is too hot", "critical: r730xd is too hot and its fans are stuck at 80%",
	}, sent.titles())

	record(watch, clock.hot(control.ModeManual), clock.hot(control.ModeAuto))
	require.Len(t, *sent, 4)
	assert.Contains(t, (*sent)[2].Message, "r730xd's fans were stuck at 80% for 30s. They run at 80% now.")
	assert.Equal(t, "r730xd handed off to the iDRAC", (*sent)[3].Title, "the handoff that failed is reported when it works")
}

// TestWatchStuckAfterOutage covers fans that are still stuck when the
// sensors read again. The command that works later is reported.
func TestWatchStuckAfterOutage(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	// ignored returns a sample whose curve asks for a speed the fans ignore.
	ignored := func() *control.Sample {
		return unsent(changed(clock.follows(), func(sample *control.Sample) { sample.Command.Percent = 20 }))
	}

	record(watch, unsent(clock.unread()), unsent(clock.unread()), ignored(), ignored(), ignored(), clock.follows(),
		clock.follows())

	assert.Equal(t, []string{
		"critical: r730xd's fans are stuck at 11%", "info: gpsu can read r730xd again",
		"warning: r730xd's fans are no longer stuck",
	}, sent.titles())
}

// TestWatchHandoffStuck covers a missing CPU temperature whose handoff fails
// at first. The handoff is reported when it works. The recovery counts from
// then.
func TestWatchHandoffStuck(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	// missing returns a sample without a CPU temperature.
	missing := func() *control.Sample { return changed(clock.hot(control.ModeAuto), blind) }

	record(watch, unsent(missing()), unsent(missing()), missing(), missing(), clock.follows())

	assert.Equal(t, []string{
		"critical: r730xd's fans are stuck at 11%", "warning: r730xd handed off to the iDRAC",
		"info: r730xd is back on its curve",
	}, sent.titles())
	assert.Contains(t, (*sent)[1].Message, "r730xd's fans were stuck at 11% for 20s. The iDRAC runs them now.")
	assert.Contains(t, (*sent)[2].Message, "The iDRAC ran the fans for 20s.")
}

// TestWatchStuckRecovers covers a server that cools while its fans are still
// stuck. The curve then asks for the speed they are stuck at. The recovery
// says they were stuck rather than at their maximum.
func TestWatchStuckRecovers(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	record(watch, unsent(clock.hot(control.ModeManual)), clock.follows())

	require.Len(t, *sent, 2)
	assert.Contains(t, (*sent)[1].Message, "r730xd's fans were stuck at 11% for 10s.")
	assert.NotContains(t, (*sent)[1].Message, "maximum")
}

// TestWatchHandoffRestarts covers a failed attempt to take the fans from the
// iDRAC. The iDRAC may have lost them from then on. Its time with them counts
// from the handoff that ends the doubt.
func TestWatchHandoffRestarts(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	// refused returns a sample whose command to take the fans failed.
	refused := func() *control.Sample {
		return changed(unsent(clock.follows()), func(sample *control.Sample) {
			sample.Mode, sample.Percent = control.ModeAuto, 0
		})
	}

	record(watch, clock.hot(control.ModeAuto), clock.hot(control.ModeAuto), refused(), refused(), refused(),
		clock.hot(control.ModeAuto), clock.follows())

	require.Len(t, *sent, 2)
	assert.Contains(t, (*sent)[1].Message, "The iDRAC ran the fans for 10s.")

	record(watch, clock.hot(control.ModeAuto), clock.hot(control.ModeAuto), refused(), refused(), refused(),
		clock.follows())

	require.Len(t, *sent, 4)
	assert.Contains(t, (*sent)[3].Message, "The iDRAC ran the fans for 20s.", "the doubt that never ended isn't counted")
}

// TestWatchUnreadable covers sensors that fail to read. One failure is a
// blip and is not reported. Two in a row are. The recovery waits for three
// good reads.
func TestWatchUnreadable(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	record(watch, clock.unread(), clock.follows())
	assert.Empty(t, *sent, "one failure is a blip")

	record(watch, clock.unread(), clock.unread(), clock.unread())
	assert.Equal(t, []string{"warning: gpsu can't read r730xd"}, sent.titles())

	record(watch, clock.follows(), clock.follows())
	assert.Len(t, *sent, 1, "two good reads are not yet a recovery")

	record(watch, clock.unread(), clock.follows(), clock.follows(), clock.follows())
	require.Len(t, *sent, 2)
	assert.Equal(t, "gpsu can read r730xd again", (*sent)[1].Title)
	assert.Contains(t, (*sent)[1].Message, "gpsu couldn't read r730xd's sensors for 1m 20s.",
		"a good read in the middle doesn't start the outage over")
}

// TestWatchHandoffFails covers an outage whose handoff fails. It is critical.
// The handoff that works later is reported while the outage lasts.
func TestWatchHandoffFails(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	record(watch, unsent(clock.unread()), unsent(clock.unread()), unsent(clock.unread()), clock.unread(),
		clock.unread(), clock.follows(), clock.follows(), clock.follows())

	assert.Equal(t, []string{
		"critical: r730xd's fans are stuck at 11%", "warning: r730xd handed off to the iDRAC",
		"info: gpsu can read r730xd again",
	}, sent.titles())
	assert.Contains(t, (*sent)[1].Message, "r730xd's fans were stuck at 11% for 30s.")
	assert.Contains(t, (*sent)[1].Message, "gpsu still can't read the server's sensors.")
}

// TestWatchHandoffFailsLater covers a handoff that works when an outage
// starts and fails after a short return of the readings. The outage was
// already reported. The stuck fans still are.
func TestWatchHandoffFailsLater(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	record(watch, clock.unread(), clock.unread(), clock.follows(), unsent(clock.unread()))
	assert.Len(t, *sent, 1, "one failure is a blip")

	record(watch, unsent(clock.unread()), unsent(clock.unread()))

	assert.Equal(t, []string{"warning: gpsu can't read r730xd", "critical: r730xd's fans are stuck at 11%"},
		sent.titles())
}

// TestWatchOverride covers an override that hands off to the iDRAC. It is
// the user's choice. It is not reported. A temperature at its limit still is
// while an override runs.
func TestWatchOverride(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}
	automatic := &control.Override{Expires: time.Unix(1000, 0), Kind: control.OverrideAuto}
	fixed := &control.Override{Expires: time.Unix(1000, 0), Kind: control.OverrideFixed, Percent: curvePercent}

	// overridden returns a sample the override to iDRAC auto decided.
	overridden := func() *control.Sample {
		sample := clock.hot(control.ModeAuto)
		sample.Override = automatic
		sample.Decision = control.Decision{Reason: control.ReasonOverride, ControlTemp: 56, Handoff: true}
		sample.Command.Reason = control.ReasonOverride

		return sample
	}

	record(watch, overridden(), overridden())
	assert.Empty(t, *sent)

	hot := clock.hot(control.ModeAuto)
	hot.Override = automatic
	record(watch, hot, overridden())

	hot, cool := clock.hot(control.ModeManual), clock.follows()
	hot.Override, cool.Override = fixed, fixed
	record(watch, hot, cool)

	assert.Equal(t, []string{
		"critical: r730xd is too hot", "info: r730xd is back on its override",
		"critical: r730xd is too hot", "info: r730xd is back on its override",
	}, sent.titles())
}

// TestWatchOverrideEnds covers an override that runs out. One the user cleared
// is not reported, even when its expiry passed during an outage. One that runs
// out during an outage is reported at the next good read.
func TestWatchOverrideEnds(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	override := &control.Override{
		Expires: time.Unix(15, 0), Actor: "local:sam", Kind: control.OverrideFixed, Percent: 40,
	}

	// under returns a sample under the override.
	under := func() *control.Sample {
		return changed(clock.follows(), func(sample *control.Sample) { sample.Override = override })
	}

	// expired returns a sample of the tick that found the override had run out.
	expired := func() *control.Sample {
		return changed(clock.follows(), func(sample *control.Sample) { sample.Expired = override })
	}

	record(watch, under(), clock.follows())
	assert.Empty(t, *sent, "an override cleared early is the user's own act")

	record(watch, under(), clock.unread(), clock.follows())
	assert.Empty(t, *sent, "cleared during a failed read")

	record(watch, under(), expired(), clock.follows())
	assert.Equal(t, []string{"info: r730xd's override ended"}, sent.titles())

	record(watch, under(), clock.unread(), expired(), clock.follows())
	assert.Len(t, *sent, 2, "it ran out during a failed read")
}

// TestWatchSilence covers a server that stops ticking. No sample shows that.
// Check reports it once after three intervals. The third tick on time is its
// recovery. A server that never ticks is reported too.
func TestWatchSilence(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	start := time.Unix(0, 0)
	clock := &ticker{at: start}

	watch.Expect("r730xd", 10*time.Second, false, start)
	watch.Expect("other", 10*time.Second, false, start)
	record(watch, clock.follows())

	watch.Check(start.Add(30 * time.Second))
	assert.Empty(t, *sent, "three intervals is not yet too long")

	watch.Check(start.Add(45 * time.Second))
	watch.Check(start.Add(60 * time.Second))
	assert.ElementsMatch(t,
		[]string{"critical: r730xd's fan control stopped", "critical: other's fan control stopped"}, sent.titles())

	clock.at = start.Add(2 * time.Minute)
	record(watch, clock.follows())
	assert.Len(t, *sent, 2, "a tick after the silence is not yet on time")

	record(watch, clock.follows(), clock.follows())
	assert.Len(t, *sent, 2, "two ticks on time are not yet a recovery")

	record(watch, clock.follows())
	require.Len(t, *sent, 3)
	assert.Equal(t, "r730xd's fan control runs again", (*sent)[2].Title)
	assert.Contains(t, (*sent)[2].Message, "gpsu had no regular readings from r730xd for 2m 30s.")
}

// TestWatchSlowOutage covers the outage of 2026-11-11. The network to the
// iDRAC and its DNS went down. Each reading then waited on DNS timeouts and
// came 20 to 40 s apart. The reads failed, and so did each handoff. The
// silence is reported once and the stuck fans once. Each clears once, after
// the server reads on time again. Neither alert alternates with its recovery
// while the readings stay slow.
func TestWatchSlowOutage(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}

	watch.Expect("r730xd", 5*time.Second, false, clock.at)

	// wait passes a gap before the next sample with a check every 5 s.
	wait := func(gap time.Duration) {
		start := clock.at

		for waited := 5 * time.Second; waited < gap; waited += 5 * time.Second {
			watch.Check(start.Add(waited))
		}

		clock.at = start.Add(gap - 10*time.Second)
	}

	for range 12 {
		wait(5 * time.Second)
		record(watch, clock.follows())
	}

	for _, gap := range []int{21, 38, 22, 35, 24, 40, 20, 33, 36, 22} {
		wait(time.Duration(gap) * time.Second)
		record(watch, unsent(clock.unread()))
	}

	for range 12 {
		wait(5 * time.Second)
		record(watch, clock.follows())
	}

	assert.Equal(t, []string{
		"critical: r730xd's fan control stopped", "critical: r730xd's fans are stuck at 11%",
		"info: r730xd's fan control runs again", "info: gpsu can read r730xd again",
	}, sent.titles())
}

// TestWatchForget covers a server that left. It is never reported silent.
func TestWatchForget(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	start := time.Unix(0, 0)

	watch.Expect("r730xd", 10*time.Second, false, start)
	watch.Forget("r730xd")
	watch.Check(start.Add(time.Hour))

	assert.Empty(t, *sent)
}

// TestWatchStopped covers gpsu starting and stopping with the servers it
// expects. A failed handoff leaves fans stuck. It is reported before gpsu says
// it stopped. A passive server's, a moved server's, and a removed server's are
// reported too. gpsu didn't control those fans when it stopped. The count of
// servers handed off leaves them out.
func TestWatchStopped(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}
	failed := []*fleet.HandoffError{
		{Err: errSilentBMC, Server: "new", Address: "new.example", Users: []string{"new"}},
		{Err: errSilentBMC, Server: "r620", Address: "r620.example", Users: []string{"r620"}},
		{Err: errSilentBMC, Server: "r720", Address: "old.example", Users: nil},
		{Err: errSilentBMC, Server: "r730xd", Address: "r730xd.example", Users: []string{"r730xd"}},
		{Err: errSilentBMC, Server: "removed", Address: "removed.example", Users: nil},
	}

	for _, server := range []string{"r730xd", "r720", "new"} {
		watch.Expect(server, 10*time.Second, false, clock.at)
	}

	watch.Expect("r620", 10*time.Second, true, clock.at)
	watch.Started(clock.at)
	watch.Record("r720", clock.unread())
	record(watch, clock.follows())
	watch.Stopped(failed, clock.at)

	assert.Equal(t, []string{
		"info: gpsu started", "critical: new's fans may be stuck", "critical: r620's fans may be stuck",
		"critical: r720's fans may be stuck", "critical: r730xd's fans are stuck at 11%",
		"critical: removed's fans may be stuck", "info: gpsu stopped",
	}, sent.titles())
	assert.Equal(t, "Fan control is starting for 3 servers. r620 is in passive mode.", (*sent)[0].Message)
	assert.Equal(t, "gpsu handed off 1 of 3 servers to their iDRACs. r620 was in passive mode.", (*sent)[6].Message)
	assert.Empty(t, (*sent)[6].Link, "it isn't about one server")
}

// TestWatchHandoffLost covers an iDRAC whose address another one took over. The notice
// goes out at once.
func TestWatchHandoffLost(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()

	watch.HandoffLost("r730xd", "bmc.example", time.Unix(5, 0))

	assert.Equal(t, []string{"critical: r730xd's fans may be stuck"}, sent.titles())
	assert.Equal(t, "r730xd", (*sent)[0].Server)
	assert.Equal(t, time.Unix(5, 0), (*sent)[0].Time)
}

// TestWatchStoppedShared covers gpsu stopping while the iDRAC that three servers use
// didn't take its fans back. One notification names it. The count of servers handed
// off leaves out both servers in active mode.
func TestWatchStoppedShared(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	now := time.Unix(0, 0)

	for server, passive := range map[string]bool{"r720": false, "r730xd": false, "twin": false, "watched": true} {
		watch.Expect(server, 10*time.Second, passive, now)
	}

	watch.Stopped([]*fleet.HandoffError{{
		Err: errSilentBMC, Server: "r730xd", Address: "bmc.example", Users: []string{"r730xd", "twin", "watched"},
	}}, now)

	assert.Equal(t, []string{"critical: r730xd's fans may be stuck", "info: gpsu stopped"}, sent.titles())
	assert.Equal(t, "gpsu handed off 1 of 3 servers to their iDRACs. watched was in passive mode.", (*sent)[1].Message)
}

// TestWatchStoppedUnsettled covers gpsu stopping after it failed to take the
// fans back from the iDRAC. That command may have worked in part. The fans
// may then be stuck.
func TestWatchStoppedUnsettled(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()
	clock := &ticker{at: time.Unix(0, 0)}
	failed := []*fleet.HandoffError{
		{Err: errSilentBMC, Server: "r730xd", Address: "r730xd.example", Users: []string{"r730xd"}},
	}

	// refused returns a sample whose command to take the fans failed.
	refused := func() *control.Sample {
		return changed(unsent(clock.follows()), func(sample *control.Sample) {
			sample.Mode, sample.Percent = control.ModeAuto, 0
		})
	}

	watch.Expect("r730xd", 10*time.Second, false, clock.at)
	record(watch, clock.hot(control.ModeAuto), refused())
	*sent = nil

	watch.Stopped(failed, clock.at)
	assert.Equal(t, []string{"critical: r730xd's fans may be stuck", "info: gpsu stopped"}, sent.titles())
}
