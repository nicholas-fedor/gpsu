// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/dell"
	"github.com/nicholas-fedor/gpsu/internal/diagnosis"
	"github.com/nicholas-fedor/gpsu/internal/fleet"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// notice is what an event says. Its message names the server and makes sense
// without the title. Some services show no title.
type notice struct {
	// title is a short summary.
	title string

	// message says what happened, what runs the fans now, and what to do.
	message string

	// severity is how urgent it is.
	severity Severity
}

// Sentences several notices share.
const (
	// maybeFixed says what fans gpsu can't tell the speed of may do.
	maybeFixed = "The fans may still run at a fixed speed."

	// passiveSent says that passive mode sent nothing.
	passiveSent = "Passive mode sent no command."
)

// How a temperature came to be past its limit. Its value follows.
const (
	// justReached is a temperature first seen at its limit.
	justReached = "reached"

	// keptRising is a temperature the maximum fan speed didn't hold.
	keptRising = "kept rising with the fans at their maximum. It is now"
)

// event returns the event that carries the notice.
//
// Parameters:
//   - server: the server it concerns, or "" for gpsu itself.
//   - link: a page about it, or "" for none.
//   - at: when it happened.
//
// Returns:
//   - Event: the event.
func (n notice) event(server, link string, at time.Time) Event {
	return Event{
		id: "", Time: at, Server: server, Title: n.title, Message: n.message, Link: link, Severity: n.severity,
	}
}

// backupFailed describes a scheduled backup that failed.
//
// Parameters:
//   - err: the failure.
//
// Returns:
//   - notice: the notice.
func backupFailed(err error) notice {
	return notice{
		title: "Scheduled backup failed", severity: SeverityWarning,
		message: sentences("gpsu couldn't save today's backup.", diagnosis.Backup(err), "gpsu tries again tomorrow."),
	}
}

// fansFreed describes stuck fans that took the command. The problem behind
// the command still lasts.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample.
//
// Returns:
//   - notice: the notice.
func fansFreed(server string, state *serverState, sample *control.Sample) notice {
	title, fans := server+" handed off to the iDRAC", "The iDRAC runs them now."
	if sample.Mode == control.ModeManual {
		title, fans = server+"'s fans are no longer stuck", "They run at "+percent(sample.Percent)+" now."
	}

	problem := ""

	switch {
	case sample.ReadErr != nil && state.unreadableSent:
		problem = "gpsu still can't read the server's sensors."
	case sample.Decision.Reason.Hot():
		problem = limitText(server, sample, justReached)
	default:
	}

	return notice{
		title: title, message: sentences(wasStuck(server, state, sample), fans, problem), severity: SeverityWarning,
	}
}

// fansStuck describes fans that ignore a command that protects the server.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample.
//
// Returns:
//   - notice: the notice.
func fansStuck(server string, sample *control.Sample) notice {
	title, hotTitle := "gpsu can't control "+server+"'s fans", server+" is too hot and gpsu can't control its fans"
	risk := "gpsu hasn't set the fans since it started."

	switch sample.Mode {
	case control.ModeManual:
		title = server + "'s fans are stuck at " + percent(sample.Percent)
		hotTitle = server + " is too hot and its fans are stuck at " + percent(sample.Percent)
		risk = lastSet(sample.Percent)
	case control.ModeAuto:
		risk = maybeFixed
	default:
	}

	if sample.ReadErr != nil {
		problem, fix := diagnosis.IDRAC(sample.ReadErr)

		return notice{
			title: title, severity: SeverityCritical,
			message: sentences("gpsu can't read "+server+"'s sensors or hand off to its iDRAC.", problem, fix, risk),
		}
	}

	problem, fix := diagnosis.IDRAC(sample.SendErr)
	cause, failed := limitText(server, sample, justReached), "gpsu couldn't hand off to the iDRAC."

	if sample.Command.Mode == control.ModeManual {
		failed = "gpsu couldn't set the fans to " + percent(sample.Command.Percent) + "."
	}

	if sample.Command.Reason.Hot() {
		title, fix, risk = hotTitle, "Check the server now.", ""
	}

	return notice{
		title: title, message: sentences(cause, failed, problem, fix, risk), severity: SeverityCritical,
	}
}

// handedOff describes a handoff that took effect for a temperature at its
// limit or a missing one.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample.
//
// Returns:
//   - notice: the notice.
func handedOff(server string, state *serverState, sample *control.Sample) notice {
	said := notice{title: server + " handed off to the iDRAC", message: "", severity: SeverityCritical}
	cause, fans := limitText(server, sample, justReached), "The iDRAC runs the fans until the server cools."

	switch {
	case !sample.Decision.Reason.Hot():
		fans = "gpsu can't set a safe fan speed without it. The iDRAC runs the fans until it returns."
	case state.onAuto() && sample.Override != nil && sample.Override.Kind == control.OverrideAuto:
		said.title, fans = server+" is too hot", "An override already keeps the fans on iDRAC auto."
	case state.stuckSent:
		cause = sentences(cause, wasStuck(server, state, sample))
	case state.limitSent() && state.autoSince.IsZero():
		cause = limitText(server, sample, keptRising)
	default:
	}

	said.message = sentences(cause, fans)

	return said
}

// handoffLost describes an iDRAC that gpsu can't hand off to because another one has
// its address now.
//
// Parameters:
//   - server: the server gpsu ran at the earlier iDRAC.
//   - address: where gpsu reached it.
//
// Returns:
//   - notice: the notice.
func handoffLost(server, address string) notice {
	return notice{
		title: server + "'s fans may be stuck", severity: SeverityCritical,
		message: sentences("Another iDRAC took over "+address+" before gpsu could hand off "+server+".",
			maybeFixed, "Run \"gpsu handoff\" against the new address of "+server+"'s iDRAC."),
	}
}

// leftStuck describes a server gpsu stopped controlling without a handoff to
// its iDRAC. The speed is known only for a server gpsu controlled until it
// stopped. A restart doesn't help with an iDRAC the server doesn't use now. The
// message then gives its address.
//
// Parameters:
//   - due: the handoff that failed.
//   - state: what the watch remembers of the server, or nil for a removed one.
//
// Returns:
//   - notice: the notice.
func leftStuck(due *fleet.HandoffError, state *serverState) notice {
	idrac, next := "its iDRAC", "Start gpsu again or run \"gpsu handoff\"."
	title, risk := due.Server+"'s fans may be stuck", maybeFixed

	switch {
	case !due.InUse():
		idrac, next = "the iDRAC at "+due.Address, "Run \"gpsu handoff\" against it."
	case state != nil && !state.passive && state.mode == control.ModeManual:
		title, risk = due.Server+"'s fans are stuck at "+percent(state.percent), lastSet(state.percent)
	default:
	}

	problem, _ := diagnosis.IDRAC(due.Err)

	return notice{
		title: title, severity: SeverityCritical,
		message: sentences("gpsu stopped before it could hand off "+due.Server+" to "+idrac+".", problem, risk, next),
	}
}

// limitReached describes a temperature at its limit or a missing one, and
// what gpsu did about it. The command is in effect.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample.
//
// Returns:
//   - notice: the notice.
func limitReached(server string, state *serverState, sample *control.Sample) notice {
	switch {
	case sample.Passive:
		return wouldProtect(server, sample)
	case sample.Command.Mode == control.ModeAuto:
		return handedOff(server, state, sample)
	default:
		return notice{
			title: server + " is too hot", severity: SeverityCritical,
			message: sentences(limitText(server, sample, justReached),
				"gpsu set the fans to "+maximum(sample.Percent)+"."),
		}
	}
}

// overrideEnded describes an override that ran out.
//
// Parameters:
//   - server: the server's name.
//   - sample: the sample of the tick that found it had run out.
//
// Returns:
//   - notice: the notice.
func overrideEnded(server string, sample *control.Sample) notice {
	what, who := server+"'s "+overrideName(sample.Expired)+" ended.", ""
	if person := personOf(sample.Expired.Actor); person != "" {
		who = "It was set by " + person + "."
	}

	return notice{
		title: server + "'s override ended", message: sentences(what, who, runningNow(server, sample)),
		severity: SeverityInfo,
	}
}

// readable describes sensors that read again.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample.
//
// Returns:
//   - notice: the notice.
func readable(server string, state *serverState, sample *control.Sample) notice {
	return notice{
		title: "gpsu can read " + server + " again", severity: SeverityInfo,
		message: sentences("gpsu couldn't read "+server+"'s sensors for "+
			span(sample.Time.Sub(state.unreadableSince))+".", runningNow(server, sample)),
	}
}

// returned describes a server back to normal after a reported limit.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample.
//
// Returns:
//   - notice: the notice.
func returned(server string, state *serverState, sample *control.Sample) notice {
	cleared, ran := clearedText(server, state.reason, sample), ranText(server, state, sample)

	if sample.Passive {
		return notice{
			title: server + " would be back on its curve", message: sentences(cleared, ran, passiveSent),
			severity: SeverityInfo,
		}
	}

	said := notice{
		title: server + " is back on its curve", message: sentences(cleared, ran, runningNow(server, sample)),
		severity: SeverityInfo,
	}

	if sample.Override != nil {
		said.title = server + " is back on its override"
	}

	return said
}

// runsAgain describes a server that ticks on time again after a silence.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample.
//
// Returns:
//   - notice: the notice.
func runsAgain(server string, state *serverState, sample *control.Sample) notice {
	return notice{
		title: server + "'s fan control runs again", severity: SeverityInfo,
		message: sentences("gpsu had no regular readings from "+server+" for "+
			span(sample.Time.Sub(state.silentSince))+".", runningNow(server, sample)),
	}
}

// silent describes a server without a reading for a while.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - silence: how long ago its last reading was.
//
// Returns:
//   - notice: the notice.
func silent(server string, state *serverState, silence time.Duration) notice {
	fans := ""

	switch {
	case state.passive:
	case state.mode == control.ModeManual, state.onAuto():
		fans = state.mode.LastSet(state.percent)
	default:
	}

	return notice{
		title: server + "'s fan control stopped", severity: SeverityCritical,
		message: sentences("gpsu has had no reading from "+server+" for "+span(silence)+".", fans,
			"Check that the iDRAC answers. Restart gpsu if it does."),
	}
}

// started describes gpsu starting.
//
// Parameters:
//   - active: the servers whose fans gpsu controls.
//   - passive: the servers in passive mode.
//
// Returns:
//   - notice: the notice.
func started(active, passive []string) notice {
	starting, watched := "", ""
	if len(active) > 0 {
		starting = "Fan control is starting for " + named(active) + "."
	}

	if len(passive) > 0 {
		watched = named(passive) + plural(passive, " is", " are") + " in passive mode."
	}

	return notice{
		title: "gpsu started", severity: SeverityInfo,
		message: cmp.Or(sentences(starting, watched), "Fan control isn't running for any server."),
	}
}

// stopped describes gpsu stopping and what became of the fans.
//
// Parameters:
//   - active: the servers whose fans gpsu controlled.
//   - passive: the servers in passive mode.
//   - left: how many servers it failed to hand off to their iDRACs.
//
// Returns:
//   - notice: the notice.
func stopped(active, passive []string, left int) notice {
	released, watched := "", ""
	to := plural(active, " to its iDRAC.", " to their iDRACs.")

	switch {
	case len(active) == 0:
	case left == 0:
		released = "gpsu handed off " + named(active) + to
	case left == len(active):
		released = "gpsu couldn't hand off " + named(active) + to
	default:
		released = fmt.Sprintf("gpsu handed off %d of %d servers%s", len(active)-left, len(active), to)
	}

	if len(passive) > 0 {
		watched = named(passive) + plural(passive, " was", " were") + " in passive mode."
	}

	return notice{
		title: "gpsu stopped", severity: SeverityInfo,
		message: cmp.Or(sentences(released, watched), "Fan control wasn't running for any server."),
	}
}

// tested describes a test notification.
//
// Parameters:
//   - actor: the subject of the admin who sent it.
//
// Returns:
//   - notice: the notice.
func tested(actor string) notice {
	said := notice{
		title: "gpsu test notification", message: "gpsu can send notifications to this target.",
		severity: SeverityInfo,
	}

	if person := personOf(actor); person != "" {
		said.message += " This test was sent by " + person + "."
	}

	return said
}

// unreadable describes sensors that cannot be read. gpsu handed off to the
// iDRAC.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample.
//
// Returns:
//   - notice: the notice.
func unreadable(server string, sample *control.Sample) notice {
	fans := "The fans stay on iDRAC auto until readings return."
	if sample.Passive {
		fans = ""
	}

	problem, fix := diagnosis.IDRAC(sample.ReadErr)

	return notice{
		title: "gpsu can't read " + server, severity: SeverityWarning,
		message: sentences("gpsu can't read "+server+"'s sensors.", problem, fix, fans),
	}
}

// wouldProtect describes what gpsu would have done in passive mode about a
// temperature at its limit or a missing one.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample.
//
// Returns:
//   - notice: the notice. It is a warning. gpsu isn't in charge of the fans.
func wouldProtect(server string, sample *control.Sample) notice {
	cause := limitText(server, sample, justReached)

	if sample.Command.Mode == control.ModeAuto {
		return notice{
			title: server + " would hand off to the iDRAC", message: sentences(cause, passiveSent),
			severity: SeverityWarning,
		}
	}

	return notice{
		title: server + " is too hot", severity: SeverityWarning,
		message: sentences(cause, "gpsu would have set the fans to "+maximum(sample.Percent)+".", passiveSent),
	}
}

// celsius formats a temperature with at most one decimal.
//
// Parameters:
//   - temp: the temperature.
//
// Returns:
//   - string: the temperature such as "39 °C" or "76.5 °C".
func celsius(temp float64) string {
	return util.OneDecimal(temp) + " °C"
}

// clearedText says how a reported limit ended. The governor also returns to
// the curve when the inlet or the exhaust at its limit gives no reading. That
// temperature may still be at its limit.
//
// Parameters:
//   - server: the server's name.
//   - reason: why the limit was reported.
//   - sample: the tick's sample.
//
// Returns:
//   - string: the sentences.
func clearedText(server string, reason control.Reason, sample *control.Sample) string {
	switch {
	case reason == control.ReasonInlet && !sample.Readings.HasInlet,
		reason == control.ReasonExhaust && !sample.Readings.HasExhaust:
		return server + "'s iDRAC reports no " + reason.Temperature() + ". It was at its limit before."
	case reason.Hot():
		return server + "'s " + reason.Temperature() + " is below its limit again."
	default:
		return server + "'s iDRAC reports the " + reason.Temperature() + " again."
	}
}

// lastSet says why stuck fans matter. The iDRAC may have carried out a later
// command whose answer got lost. The speed is therefore only the last one it
// confirmed.
//
// Parameters:
//   - speed: the last speed the iDRAC confirmed.
//
// Returns:
//   - string: the sentence.
func lastSet(speed uint8) string {
	return "The fans were last set to " + percent(speed) + " and may not speed up if the server heats up."
}

// limitText describes the temperature at its limit or the missing one. The
// control temperature isn't a sensor's own reading. The hottest CPU follows
// it when the two differ.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample.
//   - how: how the temperature came to be past its limit.
//
// Returns:
//   - string: the sentences, or "" for a sample without such a decision.
func limitText(server string, sample *control.Sample, how string) string {
	decision := &sample.Decision

	switch {
	case !decision.Handoff:
		return ""
	case !decision.Reason.Hot():
		return server + "'s iDRAC reports no " + decision.Reason.Temperature() + "."
	default:
	}

	text := fmt.Sprintf("%s's %s %s %s. Its limit is %s.", server, decision.Reason.Temperature(), how,
		celsius(decision.Temp), celsius(decision.Limit))

	if decision.Reason != control.ReasonControlTemp || len(sample.Readings.CPUs) == 0 {
		return text
	}

	hottest := celsius(slices.Max(sample.Readings.CPUs))
	if hottest == celsius(decision.Temp) {
		return text
	}

	return text + " The hottest CPU is at " + hottest + "."
}

// maximum describes the most gpsu may run the fans at.
//
// Parameters:
//   - speed: the speed in percent.
//
// Returns:
//   - string: the speed such as "100%" or "their 80% maximum".
func maximum(speed uint8) string {
	if speed == dell.MaxPercent {
		return percent(speed)
	}

	return "their " + percent(speed) + " maximum"
}

// named names one server or counts several.
//
// Parameters:
//   - servers: the servers.
//
// Returns:
//   - string: the name, or a count such as "3 servers".
func named(servers []string) string {
	if len(servers) == 1 {
		return servers[0]
	}

	return util.Counted(len(servers), "server")
}

// overrideName names an override by what it does.
//
// Parameters:
//   - override: the override.
//
// Returns:
//   - string: the name such as "40% override" or "override to iDRAC auto".
func overrideName(override *control.Override) string {
	if override.Kind == control.OverrideAuto {
		return "override to iDRAC auto"
	}

	return strconv.FormatFloat(override.Percent, 'f', -1, 64) + "% override"
}

// percent formats a fan speed.
//
// Parameters:
//   - speed: the speed in percent.
//
// Returns:
//   - string: the speed such as "11%".
func percent(speed uint8) string {
	return strconv.Itoa(int(speed)) + "%"
}

// personOf names a user from their subject. An identity provider's subject
// is often an opaque ID. It names no one.
//
// Parameters:
//   - subject: the user's subject.
//
// Returns:
//   - string: a local account's username, or "" for any other user.
func personOf(subject string) string {
	username, local := strings.CutPrefix(subject, auth.LocalPrefix)
	if !local {
		return ""
	}

	return username
}

// plural picks the words for one server or several.
//
// Parameters:
//   - servers: the servers.
//   - one: the words for one.
//   - several: the words for any other count.
//
// Returns:
//   - string: the words.
func plural(servers []string, one, several string) string {
	if len(servers) == 1 {
		return one
	}

	return several
}

// ranText says what ran the fans while a reported limit lasted and for how
// long. In passive mode it says what gpsu would have done.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the sample of the tick that ends it.
//
// Returns:
//   - string: the sentence.
func ranText(server string, state *serverState, sample *control.Sample) string {
	if state.stuckSent {
		return wasStuck(server, state, sample)
	}

	since, until := state.limitSince, sample.Time
	idrac, fans := "The iDRAC ran the fans for ", "The fans ran at their maximum for "

	if sample.Passive {
		idrac, fans = "The iDRAC would have run the fans for ", "The fans would have run at their maximum for "
	}

	if state.autoSince.IsZero() {
		return fans + span(until.Sub(since)) + "."
	}

	// A failed read can hand off after the limit was reported. An override can
	// hand off before it.
	if state.autoSince.After(since) {
		since = state.autoSince
	}

	// A failed attempt to take the fans may have ended the iDRAC's time.
	if !state.unsettledSince.IsZero() {
		until = state.unsettledSince
	}

	return idrac + span(until.Sub(since)) + "."
}

// resumed says that a server follows its override again. Fans on the way down
// to its speed still run faster.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample. Its override decided the command.
//
// Returns:
//   - string: the sentences.
func resumed(server string, sample *control.Sample) string {
	follows := server + " follows its " + overrideName(sample.Override) + " again."

	if sample.Override.Kind == control.OverrideFixed && float64(sample.Percent) != sample.Override.Percent {
		return follows + " Its fans run at " + percent(sample.Percent) + " now."
	}

	return follows
}

// runningNow says what runs a server's fans now. The iDRAC keeps them for a
// while after a handoff or an override to iDRAC auto. Fans fall slowly to a
// lower speed. The speed they run at can therefore be above the curve's or the
// override's.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample.
//
// Returns:
//   - string: the sentence.
func runningNow(server string, sample *control.Sample) string {
	switch {
	case sample.Passive:
		return "The server is in passive mode."
	case !sample.InEffect():
		return "gpsu can't control its fans right now."
	case sample.ReadErr != nil:
		return "The fans stay on iDRAC auto until readings return."
	case sample.Override.Decides(sample.Mode, sample.Command.Reason):
		return resumed(server, sample)
	case sample.Mode == control.ModeAuto:
		return "The iDRAC runs the fans for now."
	case sample.Command.Reason.Protects():
		return "The fans run at " + maximum(sample.Percent) + " for now."
	default:
		return server + " follows its curve again. Its fans run at " + percent(sample.Percent) + " now."
	}
}

// sentences joins the sentences that aren't empty.
//
// Parameters:
//   - parts: the sentences.
//
// Returns:
//   - string: the text.
func sentences(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), " ")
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

// wasStuck says how long the fans were stuck and at what speed.
//
// Parameters:
//   - server: the server's name.
//   - state: what the watch remembers of it.
//   - sample: the tick's sample.
//
// Returns:
//   - string: the sentence.
func wasStuck(server string, state *serverState, sample *control.Sample) string {
	length := span(sample.Time.Sub(state.stuckSince))
	if state.percent == 0 {
		return "gpsu couldn't control " + server + "'s fans for " + length + "."
	}

	return server + "'s fans were stuck at " + percent(state.percent) + " for " + length + "."
}
