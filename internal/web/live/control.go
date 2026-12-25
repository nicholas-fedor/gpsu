// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package live

import (
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// Controller is who controls a server's fans.
type Controller string

// Control is who controls a server's fans now and what they set.
type Control struct {
	// Expires is when an override ends, or zero.
	Expires time.Time

	// Controller is who controls the fans.
	Controller Controller

	// Reason is why the iDRAC has the fans or why they run at their maximum,
	// or "".
	Reason control.Reason

	// Override is an override's kind, or "".
	Override control.OverrideKind

	// Mode is the mode the iDRAC last confirmed.
	Mode control.Mode

	// Percent is the fan speed gpsu last set or an override's, or 0.
	Percent float64

	// Unsettled reports that a failed command may have changed the fans. Mode
	// and Percent may then differ from what the fans do.
	Unsettled bool
}

// Controllers.
const (
	// ControllerWaiting is a server without a reading yet.
	ControllerWaiting Controller = "waiting"

	// ControllerUnreadable is a server whose sensors failed to read. The iDRAC
	// has its fans unless the handoff failed too.
	ControllerUnreadable Controller = "unreadable"

	// ControllerFailed is a server whose last fan command failed. That covers
	// one that only repeats the setting the iDRAC last confirmed. An iDRAC that
	// reset runs the fans itself until a repeated command reaches it.
	ControllerFailed Controller = "failed"

	// ControllerPassive is gpsu only watching a server.
	ControllerPassive Controller = "passive"

	// ControllerHandoffDue is a passive server whose iDRAC hasn't taken the fans
	// back yet. They may keep the last speed gpsu set.
	ControllerHandoffDue Controller = "handoff_due"

	// ControllerOverride is a person's override.
	ControllerOverride Controller = "override"

	// ControllerIDRAC is the iDRAC after a hand-off.
	ControllerIDRAC Controller = "idrac"

	// ControllerCurve is gpsu following its curve.
	ControllerCurve Controller = "curve"

	// ControllerMaximum is gpsu running the fans at their maximum because a
	// temperature reached its limit.
	ControllerMaximum Controller = "maximum"
)

// ControlOf derives who controls a server's fans. Nobody is known before the
// first tick or after a failed command. After a failed read or a hand-off, the
// iDRAC has them unless the hand-off failed. Otherwise a person's override or
// gpsu has them. gpsu follows its curve or holds the maximum for a temperature
// at its limit. In passive mode, gpsu only watches. A handoff that is due comes
// before everything else.
//
// Parameters:
//   - server: the server.
//   - latest: the server's latest sample, or nil before its first.
//   - override: its active override, or nil.
//
// Returns:
//   - Control: who controls its fans.
func ControlOf(server Server, latest *Sample, override *control.Override) Control {
	state := Control{
		Expires: time.Time{}, Controller: ControllerWaiting, Reason: "", Override: "", Mode: control.ModeUnknown,
		Percent: 0, Unsettled: false,
	}

	if server.HandoffDue {
		state.Controller = ControllerHandoffDue

		return state
	}

	if latest == nil {
		return state
	}

	state.Mode, state.Unsettled, state.Percent = latest.Mode, latest.Unsettled, latest.lastPercent()

	switch {
	case latest.ReadError != "":
		state.Controller = ControllerUnreadable
	case latest.Passive:
		state.Controller = ControllerPassive
	case latest.SendError != "":
		state.Controller = ControllerFailed
	case override.Decides(latest.Mode, latest.Reason):
		state.Controller, state.Expires, state.Override = ControllerOverride, override.Expires, override.Kind
		state.Percent = override.Percent
	case latest.Mode != control.ModeManual:
		state.Controller, state.Reason = ControllerIDRAC, latest.Reason
	case latest.Reason != "":
		state.Controller, state.Reason = ControllerMaximum, latest.Reason
	default:
		state.Controller = ControllerCurve
	}

	return state
}
