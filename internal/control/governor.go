// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// Limits are the hard limits a [Governor] applies to every decision. They come
// from configuration only and nothing else changes them.
type Limits struct {
	// ReassertEvery resends the current command at least this often. A BMC
	// that reset and took fan control back then gets it handed over again.
	ReassertEvery time.Duration `json:"reassertEvery" yaml:"reassertEvery"`

	// HandoffHold keeps control with the iDRAC at least this long after a
	// handoff.
	HandoffHold time.Duration `json:"handoffHold" yaml:"handoffHold"`

	// MinPercent is the lowest fan speed gpsu sets.
	MinPercent float64 `json:"minPercent" yaml:"minPercent"`

	// MaxPercent is the highest fan speed gpsu sets.
	MaxPercent float64 `json:"maxPercent" yaml:"maxPercent"`

	// MaxStepDown is the most percent the fan speed falls in one step.
	// Increases are never limited.
	MaxStepDown float64 `json:"maxStepDown" yaml:"maxStepDown"`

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

	// reason is why control is with the iDRAC.
	reason Reason

	// mode is the mode last sent.
	mode Mode

	// limits are the hard limits.
	limits Limits

	// handoffTemp is the policy's handoff control temperature.
	handoffTemp float64

	// percent is the last manual speed sent.
	percent float64
}

// Mode is who controls the fans.
type Mode string

// Command is what a governor decided to send.
type Command struct {
	// Reason explains a handoff.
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

// ReasonReadFailed means the sensors could not be read.
const ReasonReadFailed Reason = "read_failed"

// maxPercent is the highest fan speed.
const maxPercent = 100

// ErrLimits reports limits that cannot be used.
var ErrLimits = errors.New("control: invalid limits")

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
		reason:      "",
		limits:      limits,
		handoffTemp: handoffTemp,
		percent:     0,
		mode:        ModeUnknown,
	}
}

// Govern returns the command for one decision.
//
// A handoff takes effect at once and holds for HandoffHold. After that,
// control returns only when the control temperature is at least ReturnMargin
// below the handoff temperature. A manual speed is kept within MinPercent and
// MaxPercent. It rises at once and falls by at most MaxStepDown per command.
//
// Parameters:
//   - decision: the policy's decision.
//   - now: the current time.
//
// Returns:
//   - Command: what to send and whether it is due.
func (g *Governor) Govern(decision Decision, now time.Time) Command {
	if decision.Handoff {
		if g.mode != ModeAuto {
			g.handoffAt = now
		}

		g.reason = decision.Reason

		return g.command(ModeAuto, 0, now)
	}

	if g.mode == ModeAuto && !g.mayReturn(decision, now) {
		return g.command(ModeAuto, 0, now)
	}

	target := min(max(decision.Percent, g.limits.MinPercent), g.limits.MaxPercent)
	if g.mode == ModeManual && target < g.percent {
		target = max(target, g.percent-g.limits.MaxStepDown)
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

// ReadFailed returns the command for a tick whose sensors could not be read.
// The command hands control to the iDRAC.
//
// Parameters:
//   - now: the current time.
//
// Returns:
//   - Command: the handoff.
func (g *Governor) ReadFailed(now time.Time) Command {
	return g.Govern(Decision{Reason: ReasonReadFailed, ControlTemp: 0, Percent: 0, Handoff: true}, now)
}

// Sent records that a command reached the BMC. The command is not resent
// until it is due.
//
// Parameters:
//   - command: the command that was sent.
//   - now: when it was sent.
func (g *Governor) Sent(command Command, now time.Time) {
	g.mode = command.Mode
	g.percent = float64(command.Percent)
	g.sentAt = now
}

// Validate checks the limits.
//
// Returns:
//   - error: [ErrLimits] describing the first problem.
func (l Limits) Validate() error {
	switch {
	case l.MinPercent < 0 || l.MaxPercent > maxPercent || l.MinPercent > l.MaxPercent:
		return fmt.Errorf("%w: speeds must satisfy 0 <= minPercent <= maxPercent <= 100", ErrLimits)
	case l.MaxStepDown <= 0:
		return fmt.Errorf("%w: maxStepDown must be positive", ErrLimits)
	case l.ReassertEvery <= 0 || l.HandoffHold < 0 || l.ReturnMargin < 0:
		return fmt.Errorf("%w: reassertEvery must be positive, and handoffHold and returnMargin not negative",
			ErrLimits)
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

	due := mode != g.mode || (mode == ModeManual && float64(rounded) != g.percent) ||
		now.Sub(g.sentAt) >= g.limits.ReassertEvery

	reason := Reason("")
	if mode == ModeAuto {
		reason = g.reason
	}

	return Command{Reason: reason, Mode: mode, Percent: rounded, Send: due}
}

// mayReturn reports whether control may come back from the iDRAC.
//
// Parameters:
//   - decision: a decision without a handoff.
//   - now: the current time.
//
// Returns:
//   - bool: true when the hold has passed and the control temperature is far
//     enough below the handoff temperature.
func (g *Governor) mayReturn(decision Decision, now time.Time) bool {
	return now.Sub(g.handoffAt) >= g.limits.HandoffHold &&
		decision.ControlTemp <= g.handoffTemp-g.limits.ReturnMargin
}
