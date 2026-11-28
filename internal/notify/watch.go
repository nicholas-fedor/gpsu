// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"fmt"
	"strconv"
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

// Watch turns each server's control ticks into events. It reports a handoff
// to the iDRAC at once. A handoff matters for safety. It reports sensors that
// cannot be read once they fail twice in a row. It reports an override that
// expired. [Watch.Check] reports a server whose control loop stopped
// ticking. No sample can show that. Each alert sent is paired with a
// recovery once the server is back to normal. A stopped loop counts as
// running again only once it ticks on time three times in a row. Slow ticks
// during an outage then never alternate the two.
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

	// handoffSince is when the handoff that was reported began, or the zero
	// time for none.
	handoffSince time.Time

	// maximumSince is when the reported maximum speed for a temperature at
	// its limit began, or the zero time for none.
	maximumSince time.Time

	// unreadableSince is when the sensors stopped reading, or the zero time
	// while they read.
	unreadableSince time.Time

	// override is the override in effect at the last tick, or nil.
	override *control.Override

	// handoffReason is why control was handed off or the fans went to their
	// maximum.
	handoffReason control.Reason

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

	// percent is the last manual speed sent, or 0 before any.
	percent uint8

	// unreadableSent reports that the failed reads were reported.
	unreadableSent bool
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

// Check reports each expected server whose control loop has not ticked for
// three intervals, and at least 30 s. A server whose failed reads were
// already reported is skipped. Its slow ticks are part of that outage. Call
// it on a timer.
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

		w.sink.Notify(Event{
			id: "", Time: now, Server: server, Title: server + "'s control loop stopped", Link: w.link(server),
			Severity: SeverityCritical,
			Message:  "It has not ticked for " + span(silence) + ". The fans stay where they were until it runs again.",
		})
	}
}

// Expect starts watching for a server's ticks. A server that never ticks
// is then reported too.
//
// Parameters:
//   - server: the server's name.
//   - interval: its tick interval.
//   - now: the current time.
func (w *Watch) Expect(server string, interval time.Duration, now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()

	state, ok := w.servers[server]
	if !ok {
		state = &serverState{}
		w.servers[server] = state
	}

	state.interval, state.lastTick = interval, now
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

	state, ok := w.servers[server]
	if !ok {
		state = &serverState{}
		w.servers[server] = state
	}

	if sample.Mode == control.ModeManual && sample.Sent {
		state.percent = sample.Command.Percent
	}

	w.ticked(server, state, sample)
	w.expired(server, state, sample)
	w.readings(server, state, sample)
	w.handoff(server, state, sample)
}

// event builds an event about a server.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample. The event takes its time.
//   - severity: how urgent it is.
//   - title: the summary.
//   - message: what happened.
//
// Returns:
// atMaximum describes the fans going to their maximum for a temperature at
// its limit. In passive mode it is a warning that gpsu would have done it.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample.
//
// Returns:
//   - Event: the event.
func (w *Watch) atMaximum(server string, sample *control.Sample) Event {
	event := w.event(server, sample, SeverityCritical, server+" runs its fans at the maximum speed",
		fmt.Sprintf("Reason: %s. Control temperature %s °C.",
			reasonText(sample.Decision.Reason), strconv.FormatFloat(sample.Decision.ControlTemp, 'f', 1, 64)))

	if sample.Passive {
		event.Severity, event.Title = SeverityWarning, server+" would run its fans at the maximum speed"

		event.Message += " Passive mode sent no command."
	}

	return event
}

// backOnCurve reports whether a reported handoff or maximum speed has ended
// with the curve back in control.
//
// Parameters:
//   - state: what the watch remembers of the server.
//   - sample: the tick's sample.
//
// Returns:
//   - bool: true when the curve sets the speed again.
func (*Watch) backOnCurve(state *serverState, sample *control.Sample) bool {
	reported := !state.handoffSince.IsZero() || !state.maximumSince.IsZero()

	return reported && sample.ReadErr == nil && sample.Mode == control.ModeManual && sample.Command.Reason == ""
}

// - Event: the event.
func (w *Watch) event(server string, sample *control.Sample, severity Severity, title, message string) Event {
	return Event{
		id: "", Time: sample.Time, Server: server, Title: title, Message: message, Link: w.link(server),
		Severity: severity,
	}
}

// expired reports an override that ran out. An override cleared early is
// the user's own act. It is not reported.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample.
func (w *Watch) expired(server string, state *serverState, sample *control.Sample) {
	ended := state.override

	state.override = sample.Override

	if ended == nil || sample.Override != nil || sample.Time.Before(ended.Expires) {
		return
	}

	what := "The override handing fan control to the iDRAC"
	if ended.Kind == control.OverrideFixed {
		what = "The fixed speed of " + strconv.FormatFloat(ended.Percent, 'f', 0, 64) + "%"
	}

	w.sink.Notify(w.event(server, sample, SeverityInfo, server+"'s override expired",
		what+" set by "+ended.Actor+" ended. The curve is back in control."))
}

// handedOff describes a handoff. In passive mode it is a warning that gpsu
// would have handed off.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample.
//
// Returns:
//   - Event: the event.
func (w *Watch) handedOff(server string, sample *control.Sample) Event {
	event := w.event(server, sample, SeverityCritical, server+" handed fan control to the iDRAC",
		fmt.Sprintf("Reason: %s. Control temperature %s °C.", reasonText(sample.Decision.Reason),
			strconv.FormatFloat(sample.Decision.ControlTemp, 'f', 1, 64)))

	if sample.Passive {
		event.Severity, event.Title = SeverityWarning, server+" would hand fan control to the iDRAC"

		event.Message += " Passive mode sent no command."
	}

	return event
}

// handoff reports a handoff to the iDRAC that the policy decided. One example
// is a handoff for temperature. It reports the fans going to their maximum
// for a temperature at its limit. It also reports the return to the curve.
// The governor also holds the iDRAC in control for a while after failed
// reads. That hold is part of the outage [Watch.readings] reports. It is not
// a handoff here. An override that hands control back is the user's own
// choice. It is not reported.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample.
func (w *Watch) handoff(server string, state *serverState, sample *control.Sample) {
	handed, held := decidedBy(sample)

	switch {
	case handed && state.handoffSince.IsZero():
		state.handoffSince, state.maximumSince = sample.Time, time.Time{}
		state.handoffReason = sample.Decision.Reason

		w.sink.Notify(w.handedOff(server, sample))
	case held && state.maximumSince.IsZero() && state.handoffSince.IsZero():
		state.maximumSince, state.handoffReason = sample.Time, sample.Decision.Reason

		w.sink.Notify(w.atMaximum(server, sample))
	case w.backOnCurve(state, sample):
		w.sink.Notify(w.returned(server, state, sample))

		state.handoffSince, state.maximumSince = time.Time{}, time.Time{}
	default:
	}
}

// readings reports sensors that fail to read twice in a row. It reports
// their recovery after three good reads.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample.
func (w *Watch) readings(server string, state *serverState, sample *control.Sample) {
	if sample.ReadErr != nil {
		state.failed, state.read = state.failed+1, 0

		if state.failed == 1 {
			state.unreadableSince = sample.Time
		}

		if state.failed == failedToAlert && !state.unreadableSent {
			state.unreadableSent = true

			w.sink.Notify(w.unreadable(server, state, sample))
		}

		return
	}

	state.failed, state.read = 0, state.read+1

	if state.unreadableSent && state.read == readToRecover {
		w.sink.Notify(w.event(server, sample, SeverityInfo, server+"'s sensors read again",
			"After "+span(sample.Time.Sub(state.unreadableSince))+"."))

		state.unreadableSent, state.unreadableSince = false, time.Time{}
	}
}

// returned describes the curve back in control after a reported handoff or
// maximum speed.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample.
//
// Returns:
//   - Event: the event.
func (w *Watch) returned(server string, state *serverState, sample *control.Sample) Event {
	title := server + " is back on its curve"
	if sample.Passive {
		title = server + " would be back on its curve"
	}

	since, where := state.handoffSince, "under the iDRAC"
	if since.IsZero() {
		since, where = state.maximumSince, "at the maximum speed"
	}

	return w.event(server, sample, SeverityInfo, title, fmt.Sprintf("After %s %s (%s).",
		span(sample.Time.Sub(since)), where, reasonText(state.handoffReason)))
}

// ticked notes a tick. After a reported silence it counts the ticks that
// come within two intervals of the one before. The third in a row reports
// the control loop running again. A late tick starts the count over.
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
	if state.onTime < readToRecover {
		return
	}

	w.sink.Notify(w.event(server, sample, SeverityInfo, server+"'s control loop runs again",
		"After "+span(sample.Time.Sub(state.silentSince))+"."))

	state.silentSince, state.onTime = time.Time{}, 0
}

// unreadable describes sensors that cannot be read. gpsu then hands control
// to the iDRAC. When that handback fails too, the fans stay at the last
// speed gpsu set. That is critical.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample.
//
// Returns:
//   - Event: the event.
func (w *Watch) unreadable(server string, state *serverState, sample *control.Sample) Event {
	switch {
	case sample.Passive:
		return w.event(server, sample, SeverityWarning, server+"'s sensors cannot be read", sample.ReadErr.Error()+".")
	case sample.SendErr != nil:
		speed := "their last speed"
		if state.percent > 0 {
			speed = strconv.Itoa(int(state.percent)) + "%"
		}

		return w.event(server, sample, SeverityCritical, server+" cannot be read or handed back to the iDRAC",
			sample.ReadErr.Error()+". gpsu could not reach the iDRAC to hand fan control back either. "+
				"The fans stay at "+speed+" until it can.")
	default:
		return w.event(server, sample, SeverityWarning, server+"'s sensors cannot be read",
			sample.ReadErr.Error()+". gpsu handed fan control to the iDRAC until they read again.")
	}
}

// decidedBy reports what the governor did with a handoff the policy decided.
// A failed read and an override are not the policy's decisions.
//
// Parameters:
//   - sample: the tick's sample.
//
// Returns:
//   - handed: control went to the iDRAC.
//   - held: the fans run at their maximum for a temperature at its limit.
func decidedBy(sample *control.Sample) (handed, held bool) { //nolint:nonamedreturns // Same-type returns need names.
	decided := sample.ReadErr == nil && sample.Override == nil && sample.Decision.Handoff

	return decided && sample.Command.Mode == control.ModeAuto, decided && sample.Command.Mode == control.ModeManual
}

// reasonText describes why control went to the iDRAC.
//
// Parameters:
//   - reason: the reason.
//
// Returns:
//   - string: the description.
func reasonText(reason control.Reason) string {
	switch reason {
	case control.ReasonControlTemp:
		return "the control temperature reached its limit"
	case control.ReasonInlet:
		return "the inlet temperature reached its limit"
	case control.ReasonExhaust:
		return "the exhaust temperature reached its limit"
	case control.ReasonNoCPU:
		return "no CPU temperature read"
	case control.ReasonNoInlet:
		return "no inlet temperature read"
	default:
		return string(reason)
	}
}

// span describes a length of time in its two largest units such as "2h 5m"
// or "45s".
//
// Parameters:
//   - length: the length.
//
// Returns:
//   - string: the description.
func span(length time.Duration) string {
	length = length.Round(time.Second)

	hours := int(length / time.Hour)
	minutes := int(length % time.Hour / time.Minute)
	seconds := int(length % time.Minute / time.Second)

	switch {
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	case minutes > 0:
		return fmt.Sprintf("%dm %ds", minutes, seconds)
	default:
		return fmt.Sprintf("%ds", seconds)
	}
}

// BackupFailed describes a scheduled backup that failed.
//
// Parameters:
//   - err: the failure.
//   - now: when it failed.
//
// Returns:
//   - Event: the event.
func BackupFailed(err error, now time.Time) Event {
	return Event{
		id: "", Time: now, Server: "", Title: "A scheduled backup failed", Link: "", Severity: SeverityWarning,
		Message: err.Error() + ". gpsu tries again tomorrow.",
	}
}

// NotHandedBack describes a server whose fan control was not handed back to
// the iDRAC when gpsu stopped.
//
// Parameters:
//   - server: the server's name.
//   - err: the failure.
//   - now: when gpsu stopped.
//
// Returns:
//   - Event: the event.
func NotHandedBack(server string, err error, now time.Time) Event {
	return Event{
		id: "", Time: now, Server: server, Title: server + "'s fans were not handed back to the iDRAC", Link: "",
		Severity: SeverityCritical,
		Message: err.Error() + ". The fans stay at their last speed until something hands them back, " +
			"such as gpsu handoff.",
	}
}
