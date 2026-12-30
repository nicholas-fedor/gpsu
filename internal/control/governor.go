// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"errors"
	"math"
	"strconv"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// Limits are the hard limits a [Governor] applies to every decision. They come
// from configuration only and nothing else changes them.
type Limits struct {
	// ReassertEvery resends the current command at least this often. A BMC
	// that reset and took fan control back then gets it handed over again.
	ReassertEvery time.Duration `json:"reassertEvery" yaml:"reassertEvery"`

	// HandoffHold keeps control with the iDRAC at least this long after a
	// handoff. It also keeps the fans at their maximum at least this long
	// after a temperature reached its limit.
	HandoffHold time.Duration `json:"handoffHold" yaml:"handoffHold"`

	// HandoffAfter is how long the fans run at their maximum past a
	// temperature's limit before gpsu hands control to the iDRAC. It hands
	// off then only when a temperature at its limit is hotter than when the
	// maximum began. Zero hands off at once. With MaxPercent at 100 gpsu
	// never hands off for temperature. The iDRAC cannot run the fans faster.
	HandoffAfter time.Duration `json:"handoffAfter" yaml:"handoffAfter"`

	// MinPercent is the lowest fan speed gpsu sets.
	MinPercent float64 `json:"minPercent" yaml:"minPercent"`

	// MaxPercent is the highest fan speed gpsu sets.
	MaxPercent float64 `json:"maxPercent" yaml:"maxPercent"`

	// MaxFallPerMinute is the most percent the fan speed falls in a minute.
	// The fall allowed at a tick is in proportion to the time since the last
	// one. Increases are never limited.
	MaxFallPerMinute float64 `json:"maxFallPerMinute" yaml:"maxFallPerMinute"`

	// ReturnMargin is how many degrees below the handoff temperature the
	// control temperature must fall before gpsu takes control back.
	ReturnMargin float64 `json:"returnMargin" yaml:"returnMargin"`
}

// Governor turns policy decisions into fan commands within the limits.
type Governor struct {
	// handoffAt is when control last went to the iDRAC.
	handoffAt time.Time

	// sentAt is when the last command was sent.
	sentAt time.Time

	// governedAt is when the last command was decided.
	governedAt time.Time

	// hotSince is when the fans went to their maximum for a temperature at
	// its limit. It is zero when they are not held there.
	hotSince time.Time

	// hotFrom holds each temperature that has a limit as it was when the fans
	// went to their maximum. One without a reading then is added at its first
	// reading. The key is the temperature's handoff reason.
	hotFrom map[Reason]float64

	// reason is why control is with the iDRAC.
	reason Reason

	// mode is the mode last sent.
	mode Mode

	// limits are the hard limits.
	limits Limits

	// handoffTemp is the policy's handoff control temperature.
	handoffTemp float64

	// level is the last manual speed decided before rounding. Falls are
	// limited from it.
	level float64

	// percent is the last manual speed sent.
	percent uint8

	// unsettled reports that a command for another mode or speed failed. The
	// BMC may still have carried it out.
	unsettled bool
}

// Mode is who controls the fans.
type Mode string

// Command is what a governor decided to send.
type Command struct {
	// Reason explains a handoff or a manual speed held at the maximum.
	Reason Reason

	// Mode is who should control the fans.
	Mode Mode

	// Percent is the manual speed when Mode is [ModeManual].
	Percent uint8

	// Send reports that the command must be sent now. A command already in
	// effect is only sent again when it is due for reassertion.
	Send bool
}

// Fan control modes. They are metric label values. The set must stay fixed.
const (
	// ModeUnknown means no command was sent yet.
	ModeUnknown Mode = "unknown"

	// ModeManual means gpsu sets the fan speed.
	ModeManual Mode = "manual"

	// ModeAuto means the iDRAC's own thermal algorithm sets the fan speed.
	ModeAuto Mode = "auto"
)

// The governor's own reasons.
const (
	// ReasonReadFailed means the sensors could not be read.
	ReasonReadFailed Reason = "read_failed"

	// ReasonTooWarm means an override to iDRAC auto has ended and the control
	// temperature is still too close to its limit for gpsu to take the fans
	// back. It never starts a handoff.
	ReasonTooWarm Reason = "too_warm"
)

// maxPercent is the highest fan speed.
const maxPercent = 100

// ErrLimits reports limits that cannot be used.
var ErrLimits = errors.New("control: invalid limits")

// LastSet says what the fans were last set to.
//
// Parameters:
//   - percent: the fan speed. Only [ModeManual] names it.
//
// Returns:
//   - string: the sentence, or "" for [ModeUnknown].
func (m Mode) LastSet(percent uint8) string {
	switch m {
	case ModeManual:
		return "The fans were last set to " + strconv.Itoa(int(percent)) + "%."
	case ModeAuto:
		return "The fans were last on iDRAC auto."
	default:
		return ""
	}
}

// NewGovernor returns a governor that has sent nothing yet.
//
// Parameters:
//   - limits: the hard limits.
//   - handoffTemp: the policy's handoff control temperature.
//
// Returns:
//   - *Governor: the governor.
func NewGovernor(limits Limits, handoffTemp float64) *Governor {
	return &Governor{
		handoffAt:   time.Time{},
		sentAt:      time.Time{},
		governedAt:  time.Time{},
		hotSince:    time.Time{},
		reason:      "",
		limits:      limits,
		handoffTemp: handoffTemp,
		hotFrom:     nil,
		percent:     0,
		level:       0,
		mode:        ModeUnknown,
		unsettled:   false,
	}
}

// Failed records that a command failed. The BMC may still have carried it out.
// Its answer can get lost, and a manual speed needs two requests. The next
// command is then due at once, even one that repeats the last one sent. A
// failed command that asked for nothing new leaves no doubt.
//
// Parameters:
//   - command: the command that failed.
func (g *Governor) Failed(command Command) {
	if command.Mode != g.mode || command.Percent != g.percent {
		g.unsettled = true
	}
}

// Govern returns the command for one decision.
//
// A temperature at its limit runs the fans at MaxPercent at once. They stay
// there at least for HandoffHold. Below a MaxPercent of 100, control goes to
// the iDRAC after HandoffAfter at the maximum once any temperature at its limit
// is hotter than when the maximum began. The command's reason then names that
// temperature. Any other handoff takes effect at once and holds for HandoffHold.
// After either hold, the curve takes over again only when the control
// temperature is at least ReturnMargin below the handoff temperature. A
// manual speed is kept within MinPercent and MaxPercent. It rises at once. It
// falls at most MaxFallPerMinute in a minute. A speed that isn't a finite
// number runs the fans at MaxPercent.
//
// Parameters:
//   - decision: the policy's decision.
//   - now: the current time.
//
// Returns:
//   - Command: what to send and whether it is due.
func (g *Governor) Govern(decision Decision, now time.Time) Command {
	if decision.Handoff {
		return g.handOff(decision, now)
	}

	if g.mode == ModeAuto && !g.mayReturn(g.handoffAt, decision, now) {
		return g.holdAuto(now)
	}

	if !g.hotSince.IsZero() {
		if !g.mayReturn(g.hotSince, decision, now) {
			// A temperature can get its first reading while none is at its limit.
			g.trackHot(decision, now)

			return g.command(ModeManual, g.limits.MaxPercent, now)
		}

		g.hotSince = time.Time{}
	}

	// NaN would pass through the limits and become a speed of 0%.
	if !util.Finite(decision.Percent) {
		decision.Percent = g.limits.MaxPercent
	}

	target := min(max(decision.Percent, g.limits.MinPercent), g.limits.MaxPercent)
	if g.mode == ModeManual && target < g.level {
		target = max(target, g.level-g.limits.MaxFallPerMinute*now.Sub(g.governedAt).Minutes())
	}

	g.reason = ""

	return g.command(ModeManual, target, now)
}

// Mode returns the mode last sent.
//
// Returns:
//   - Mode: the mode, or [ModeUnknown] before the first command.
func (g *Governor) Mode() Mode {
	return g.mode
}

// Percent returns the manual speed last sent.
//
// Returns:
//   - uint8: the speed, or zero unless the mode last sent is [ModeManual].
func (g *Governor) Percent() uint8 {
	return g.percent
}

// ReadFailed returns the command for a tick whose sensors could not be read.
// The command hands control to the iDRAC.
//
// Parameters:
//   - now: the current time.
//
// Returns:
//   - Command: the handoff.
func (g *Governor) ReadFailed(now time.Time) Command {
	return g.Govern(Decision{
		Reason: ReasonReadFailed, ControlTemp: 0, Temp: 0, Limit: 0, Percent: 0, Handoff: true, limited: nil,
	}, now)
}

// Sent records that a command reached the BMC. The command is not resent
// until it is due. A handoff starts its hold and ends the time at the maximum.
//
// Parameters:
//   - command: the command that was sent.
//   - now: when it was sent.
func (g *Governor) Sent(command Command, now time.Time) {
	if command.Mode == ModeAuto && g.mode != ModeAuto {
		g.handoffAt, g.hotSince = now, time.Time{}
	}

	g.mode = command.Mode
	g.percent = command.Percent
	g.sentAt = now
	g.unsettled = false
}

// Unsettled reports whether a failed command may have changed the mode or the
// speed.
//
// Returns:
//   - bool: true until the next command that reaches the BMC.
func (g *Governor) Unsettled() bool {
	return g.unsettled
}

// Validate checks the limits.
//
// Returns:
//   - error: [ErrLimits] describing the first problem.
func (l Limits) Validate() error {
	switch {
	case !util.Finite(l.MaxFallPerMinute, l.ReturnMargin):
		return refusal.Newf(ErrLimits, "the maximum slowdown per minute and the resume margin must be finite numbers")
	case !util.Within(l.MinPercent, 0, maxPercent) || !util.Within(l.MaxPercent, 0, maxPercent):
		return refusal.Newf(ErrLimits, "the minimum and maximum fan speeds must be from 0 to 100%%")
	case l.MinPercent > l.MaxPercent:
		return refusal.Newf(ErrLimits, "the minimum fan speed can't be above the maximum fan speed")
	case l.MaxFallPerMinute <= 0:
		return refusal.Newf(ErrLimits, "the maximum slowdown per minute must be above 0%%")
	case l.ReassertEvery <= 0:
		return refusal.Newf(ErrLimits, "the time between resending the speed must be longer than zero")
	case min(l.HandoffHold, l.HandoffAfter) < 0 || l.ReturnMargin < 0:
		return refusal.Newf(ErrLimits, "the handoff times and the resume margin can't be negative")
	default:
		return nil
	}
}

// command builds a command and decides whether it is due.
//
// Parameters:
//   - mode: the mode to command.
//   - percent: the manual speed.
//   - now: the current time.
//
// Returns:
//   - Command: the command.
func (g *Governor) command(mode Mode, percent float64, now time.Time) Command {
	rounded := uint8(math.Ceil(percent))

	g.governedAt, g.level = now, percent

	due := mode != g.mode || g.unsettled || (mode == ModeManual && rounded != g.percent) ||
		now.Sub(g.sentAt) >= g.limits.ReassertEvery

	return Command{Reason: g.reason, Mode: mode, Percent: rounded, Send: due}
}

// escalation finds why the fans held at their maximum should go to the iDRAC.
//
// Parameters:
//   - decision: a decision with a hot reason.
//   - now: the current time.
//
// Returns:
//   - Reason: the temperature to hand off for, or "" to stay at the maximum.
//     It is always "" with a MaxPercent of 100. With a HandoffAfter of zero it
//     is the decision's own. Otherwise it is one at its limit that is hotter
//     than when the maximum began, once HandoffAfter has passed.
func (g *Governor) escalation(decision Decision, now time.Time) Reason {
	switch {
	case g.limits.MaxPercent >= maxPercent:
		return ""
	case g.limits.HandoffAfter == 0:
		return decision.Reason
	case now.Sub(g.hotSince) < g.limits.HandoffAfter:
		return ""
	default:
	}

	for _, temp := range decision.limited {
		if temp.atLimit() && temp.temp > g.hotFrom[temp.reason] {
			return temp.reason
		}
	}

	return ""
}

// handOff returns the command for a decision the policy could not set a
// speed for. A temperature at its limit runs the fans at their maximum until
// one escalates. Control with the iDRAC stays there. The reason for a handoff
// then stays as long as its temperature is at its limit.
//
// Parameters:
//   - decision: a decision with a handoff.
//   - now: the current time.
//
// Returns:
//   - Command: the maximum speed or the handoff.
func (g *Governor) handOff(decision Decision, now time.Time) Command {
	reason := decision.Reason

	switch {
	case !decision.Reason.Hot():
		// The handoff can fail to send. The fans then aren't held at their
		// maximum for a temperature that may be fine by the next reading.
		g.hotSince = time.Time{}
	case g.mode != ModeAuto:
		g.trackHot(decision, now)

		reason = g.escalation(decision, now)
		if reason == "" {
			g.reason = decision.Reason

			return g.command(ModeManual, g.limits.MaxPercent, now)
		}
	default:
		reason = decision.about(g.reason).Reason
	}

	g.reason = reason

	return g.command(ModeAuto, 0, now)
}

// holdAuto returns the command that keeps the fans with the iDRAC after a
// handoff. An override explains that only until HandoffHold has passed. After
// that the temperature does.
//
// Parameters:
//   - now: the current time.
//
// Returns:
//   - Command: the iDRAC's control.
func (g *Governor) holdAuto(now time.Time) Command {
	if g.reason == ReasonOverride && now.Sub(g.handoffAt) >= g.limits.HandoffHold {
		g.reason = ReasonTooWarm
	}

	return g.command(ModeAuto, 0, now)
}

// mayReturn reports whether the curve may take over again after a handoff
// or a maximum speed.
//
// Parameters:
//   - since: when the handoff or the maximum began.
//   - decision: a decision without a handoff.
//   - now: the current time.
//
// Returns:
//   - bool: true when the hold has passed and the control temperature is far
//     enough below the handoff temperature.
func (g *Governor) mayReturn(since time.Time, decision Decision, now time.Time) bool {
	return now.Sub(since) >= g.limits.HandoffHold &&
		decision.ControlTemp <= g.handoffTemp-g.limits.ReturnMargin
}

// trackHot starts the time at the maximum speed when it hasn't begun. It keeps
// the first reading of each temperature to compare later ones with.
//
// Parameters:
//   - decision: the policy's decision.
//   - now: the current time.
func (g *Governor) trackHot(decision Decision, now time.Time) {
	if g.hotSince.IsZero() {
		g.hotSince, g.hotFrom = now, make(map[Reason]float64, len(decision.limited))
	}

	for _, temp := range decision.limited {
		if _, known := g.hotFrom[temp.reason]; !known {
			g.hotFrom[temp.reason] = temp.temp
		}
	}
}
