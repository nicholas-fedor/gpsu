// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// Sink takes events. [Notifier] implements it.
type Sink interface {
	// Notify takes one event. It must not block.
	//
	// Parameters:
	//   - event: the event.
	Notify(event Event)
}

// Watch turns each server's control ticks into events. It reports a
// temperature at its limit and a handoff to the iDRAC at once. Both matter
// for safety. It reports sensors that cannot be read once they fail twice in
// a row. It reports an override that ended. [Watch.Check] reports a server
// without a reading for a while. No sample can show that.
//
// An alert says whether the fan command behind it took effect. Fans that
// ignore it are reported as stuck. They are reported again once they take
// it.
//
// Each alert sent is paired with a recovery once the server is back to
// normal. A server without readings counts as running again only once it
// ticks on time three times in a row. Slow ticks during an outage then never
// alternate the two.
type Watch struct {
	// sink takes the events.
	sink Sink

	// link returns a server's page, or "" for none.
	link func(server string) string

	// servers are each server's state.
	servers map[string]*serverState

	// mu guards servers.
	mu sync.Mutex
}

// serverState is what a watch remembers of one server.
type serverState struct {
	// lastTick is when the server last ticked or when it was expected.
	lastTick time.Time

	// silentSince is when the reported silence began, or the zero time for
	// none.
	silentSince time.Time

	// limitSince is when the reported handoff or maximum speed began, or the
	// zero time for none.
	limitSince time.Time

	// unreadableSince is when the first read of the last outage failed.
	unreadableSince time.Time

	// stuckSince is when the fans first ignored a command that protects the
	// server, or the zero time while they take each one.
	stuckSince time.Time

	// autoSince is when the iDRAC took the fans, or the zero time while gpsu
	// has them.
	autoSince time.Time

	// override is the override in effect at the last tick that read, or nil.
	override *control.Override

	// reason is why the last reported handoff or maximum speed began.
	reason control.Reason

	// mode is the mode in effect after the last tick, or "" before any.
	mode control.Mode

	// interval is the server's tick interval, or zero when it is not
	// expected.
	interval time.Duration

	// failed counts the reads that failed in a row.
	failed int

	// read counts the reads that worked in a row.
	read int

	// onTime counts the ticks in a row that came on time since a reported
	// silence.
	onTime int

	// percent is the manual speed in effect after the last tick.
	percent uint8

	// passive reports a server in passive mode.
	passive bool

	// handedOff reports that limitSince is about a handoff.
	handedOff bool

	// unreadableSent reports that the failed reads were reported.
	unreadableSent bool

	// stuckSent reports that the stuck fans were reported.
	stuckSent bool

	// unsettled reports that a failed command may have taken the fans from the
	// iDRAC.
	unsettled bool
}

// How many ticks in a row change a condition.
const (
	// failedToAlert is how many failed reads in a row are reported.
	failedToAlert = 2

	// readToRecover is how many good reads in a row end a reported failure.
	readToRecover = 3

	// silentTicks is how many tick intervals without a tick are reported.
	silentTicks = 3

	// onTimeTicks is how many tick intervals after the last a tick may come
	// and still be on time.
	onTimeTicks = 2

	// onTimeToRecover is how many ticks on time in a row end a reported
	// silence.
	onTimeToRecover = 3

	// minSilence is the shortest silence reported.
	minSilence = 30 * time.Second
)

var _ control.Recorder = (*Watch)(nil)

// NewWatch returns a watch that sends its events to sink.
//
// Parameters:
//   - sink: takes the events.
//   - link: returns a server's page, or "" for none.
//
// Returns:
//   - *Watch: the watch.
func NewWatch(sink Sink, link func(server string) string) *Watch {
	return &Watch{sink: sink, link: link, servers: map[string]*serverState{}, mu: sync.Mutex{}}
}

// alerted reports whether an alert about the server's sensors or temperatures
// waits for its recovery.
//
// Returns:
//   - bool: true while the problem lasts.
func (s *serverState) alerted() bool {
	return s.unreadableSent || s.limitSent()
}

// limitSent reports whether an alert about a temperature at its limit or a
// missing one waits for its recovery.
//
// Returns:
//   - bool: true while the fans are at their maximum or on iDRAC auto for it.
func (s *serverState) limitSent() bool {
	return !s.limitSince.IsZero()
}

// note keeps what runs the fans after a tick.
//
// Parameters:
//   - sample: the tick's sample.
func (s *serverState) note(sample *control.Sample) {
	switch {
	case sample.Mode != control.ModeAuto:
		s.autoSince = time.Time{}
	case s.autoSince.IsZero():
		s.autoSince = sample.Time
	default:
	}

	s.mode, s.percent, s.unsettled = sample.Mode, sample.Percent, sample.Unsettled
}

// onAuto reports whether the iDRAC surely runs the fans.
//
// Returns:
//   - bool: false when gpsu has them or may have taken them.
func (s *serverState) onAuto() bool {
	return s.mode == control.ModeAuto && !s.unsettled
}

// BackupFailed says that a scheduled backup failed.
//
// Parameters:
//   - err: the failure.
//   - now: when it failed.
func (w *Watch) BackupFailed(err error, now time.Time) {
	w.tell("", now, backupFailed(err))
}

// Check reports each expected server that has not ticked for three
// intervals, and at least 30 s. A server whose failed reads were already
// reported is skipped. Its slow ticks are part of that outage. Call it on a
// timer.
//
// Parameters:
//   - now: the current time.
func (w *Watch) Check(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()

	for server, state := range w.servers {
		silence, limit := now.Sub(state.lastTick), max(silentTicks*state.interval, minSilence)
		if state.interval == 0 || !state.silentSince.IsZero() || state.unreadableSent || silence <= limit {
			continue
		}

		state.silentSince = state.lastTick

		w.tell(server, now, silent(server, state, silence))
	}
}

// Expect starts watching for a server's ticks. A server that never ticks
// is then reported too.
//
// Parameters:
//   - server: the server's name.
//   - interval: its tick interval.
//   - passive: true for a server in passive mode.
//   - now: the current time.
func (w *Watch) Expect(server string, interval time.Duration, passive bool, now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()

	state := w.stateOf(server)

	state.interval, state.passive, state.lastTick = interval, passive, now
}

// Forget stops watching a server. A server that left is then never
// reported silent.
//
// Parameters:
//   - server: the server's name.
func (w *Watch) Forget(server string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	delete(w.servers, server)
}

// Record reads one tick's sample. It only compares and queues. It never
// slows the tick.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample.
func (w *Watch) Record(server string, sample *control.Sample) {
	w.mu.Lock()
	defer w.mu.Unlock()

	state := w.stateOf(server)

	w.ticked(server, state, sample)
	w.expired(server, state, sample)
	w.readings(server, state, sample)
	w.limits(server, state, sample)

	if sample.InEffect() {
		w.freed(server, state, sample)
	} else {
		w.stuck(server, state, sample)
	}

	// The notices above say at which speed the fans were stuck. That is the
	// speed after the tick before.
	state.note(sample)
}

// Started says that gpsu started with the servers it expects.
//
// Parameters:
//   - now: when it started.
func (w *Watch) Started(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.tell("", now, started(w.expected()))
}

// Stopped says that gpsu stopped. It first reports each server whose fans
// stay at the speed gpsu set because the handoff to its iDRAC failed. A
// failure doesn't matter for a server the iDRAC already controls.
//
// Parameters:
//   - released: each failed handoff by server name.
//   - now: when it stopped.
func (w *Watch) Stopped(released map[string]error, now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()

	active, passive := w.expected()
	left := 0

	for _, server := range active {
		state, err := w.servers[server], released[server]
		if err == nil || state.onAuto() {
			continue
		}

		left++

		w.tell(server, now, leftStuck(server, state, err))
	}

	w.tell("", now, stopped(active, passive, left))
}

// expected splits the servers by their mode in name order. The caller holds
// the lock.
//
// Returns:
//   - active: the servers whose fans gpsu controls.
//   - passive: the servers in passive mode.
//
//nolint:nonamedreturns // Same-type returns need names.
func (w *Watch) expected() (active, passive []string) {
	for _, server := range slices.Sorted(maps.Keys(w.servers)) {
		if w.servers[server].passive {
			passive = append(passive, server)
		} else {
			active = append(active, server)
		}
	}

	return active, passive
}

// expired reports an override that ran out. An override cleared early is
// the user's own act. It is not reported. A failed read shows no override.
// One that ends during an outage is therefore reported at the next good
// read.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample.
func (w *Watch) expired(server string, state *serverState, sample *control.Sample) {
	if sample.ReadErr != nil {
		return
	}

	ended := state.override

	state.override = sample.Override

	if ended == nil || sample.Override != nil || sample.Time.Before(ended.Expires) {
		return
	}

	w.tell(server, sample.Time, overrideEnded(server, ended, sample))
}

// freed reports stuck fans that took a command. Fans that follow the curve
// again during an outage are left to the notice that ends the outage.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample. Its command is in effect.
func (w *Watch) freed(server string, state *serverState, sample *control.Sample) {
	if state.stuckSent && (sample.Command.Reason.Protects() || !state.unreadableSent) {
		// A command for the speed the fans are stuck at isn't always sent. It
		// then says nothing about whether they are still stuck.
		if !sample.Sent {
			return
		}

		w.tell(server, sample.Time, fansFreed(server, state, sample))

		// The handoff or the maximum speed lasts from when it took effect.
		if state.limitSent() {
			state.limitSince, state.handedOff = sample.Time, sample.Mode == control.ModeAuto
		}
	}

	state.stuckSince, state.stuckSent = time.Time{}, false
}

// limits reports a temperature at its limit or a missing one. The fans then
// go to their maximum or to the iDRAC. Fans that ignore the command are
// reported as stuck instead. It also reports the return to the curve. The
// governor keeps the iDRAC in control for a while after failed reads too. That
// hold is part of the outage. It is not reported here.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample.
func (w *Watch) limits(server string, state *serverState, sample *control.Sample) {
	limited, reported := sample.Decision.Reason.Protects(), state.limitSent()
	handoff := limited && sample.Command.Mode == control.ModeAuto

	switch {
	case handoff && !state.handedOff, limited && !reported:
		if sample.InEffect() {
			w.tell(server, sample.Time, limitReached(server, state, sample))
		}

		state.reason, state.stuckSent = sample.Decision.Reason, false
		state.limitSince, state.handedOff = sample.Time, handoff
	case reported && sample.InEffect() && !sample.Command.Reason.Protects():
		w.tell(server, sample.Time, returned(server, state, sample))

		state.limitSince, state.handedOff, state.stuckSent = time.Time{}, false, false
	default:
	}
}

// readings reports sensors that fail to read twice in a row. Fans that then
// ignore the handoff are reported as stuck instead. It reports the sensors'
// recovery after three good reads.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample.
func (w *Watch) readings(server string, state *serverState, sample *control.Sample) {
	if sample.ReadErr != nil {
		state.failed, state.read = state.failed+1, 0

		if state.failed == 1 && !state.unreadableSent {
			state.unreadableSince = sample.Time
		}

		if state.failed == failedToAlert && !state.unreadableSent {
			state.unreadableSent, state.stuckSent = true, false

			if sample.InEffect() {
				w.tell(server, sample.Time, unreadable(server, sample))
			}
		}

		return
	}

	state.failed, state.read = 0, state.read+1

	if state.unreadableSent && state.read == readToRecover {
		w.tell(server, sample.Time, readable(server, state, sample))

		state.unreadableSent = false
	}
}

// stateOf returns what the watch remembers of a server. A new server starts
// with nothing. The caller holds the lock.
//
// Parameters:
//   - server: the server's name.
//
// Returns:
//   - *serverState: the state.
func (w *Watch) stateOf(server string) *serverState {
	state, ok := w.servers[server]
	if !ok {
		state = &serverState{}
		w.servers[server] = state
	}

	return state
}

// stuck reports fans that ignore a command that protects the server. It
// reports them once for each problem behind the command. A first failed read
// can be a blip. It is not reported.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample. Its command isn't in effect.
func (w *Watch) stuck(server string, state *serverState, sample *control.Sample) {
	if !sample.Command.Reason.Protects() {
		return
	}

	if state.stuckSince.IsZero() {
		state.stuckSince = sample.Time
	}

	if state.alerted() && !state.stuckSent && state.failed != 1 {
		state.stuckSent = true

		w.tell(server, sample.Time, fansStuck(server, sample))
	}
}

// tell sends an event.
//
// Parameters:
//   - server: the server it concerns, or "" for gpsu itself.
//   - at: when it happened.
//   - said: what it says.
func (w *Watch) tell(server string, at time.Time, said notice) {
	link := ""
	if server != "" {
		link = w.link(server)
	}

	w.sink.Notify(said.event(server, link, at))
}

// ticked notes a tick. After a reported silence it counts the ticks that
// come within two intervals of the one before. The third in a row reports
// fan control running again. A late tick starts the count over.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample.
func (w *Watch) ticked(server string, state *serverState, sample *control.Sample) {
	gap := sample.Time.Sub(state.lastTick)

	state.lastTick = sample.Time

	if state.silentSince.IsZero() {
		return
	}

	if gap > onTimeTicks*state.interval {
		state.onTime = 0

		return
	}

	state.onTime++
	if state.onTime < onTimeToRecover {
		return
	}

	w.tell(server, sample.Time, runsAgain(server, state, sample))

	state.silentSince, state.onTime = time.Time{}, 0
}
