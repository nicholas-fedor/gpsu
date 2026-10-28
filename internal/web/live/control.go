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

	// Percent is the fan speed gpsu or an override set, or 0.
	Percent float64
}

// Controllers.
const (
	// ControllerWaiting is a server without a reading yet.
	ControllerWaiting Controller = "waiting"

	// ControllerUnreadable is a server whose sensors failed to read. The iDRAC
	// has its fans.
	ControllerUnreadable Controller = "unreadable"

	// ControllerPassive is gpsu only watching a server.
	ControllerPassive Controller = "passive"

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
// first tick. After a failed read or a hand-off, the iDRAC has them. Otherwise
// a person's override or gpsu has them. gpsu follows its curve or holds the
// maximum for a temperature at its limit. In passive mode, gpsu only watches.
//
// Parameters:
//   - latest: the server's latest sample.
//   - ok: false before its first sample.
//   - override: its active override, or nil.
//
// Returns:
//   - Control: who controls its fans.
func ControlOf(latest *Sample, ok bool, override *control.Override) Control {
	state := Control{Expires: time.Time{}, Controller: ControllerWaiting, Reason: "", Override: "", Percent: 0}

	switch {
	case !ok:
	case latest.ReadError != "":
		state.Controller = ControllerUnreadable
	case latest.Passive:
		state.Controller = ControllerPassive
	case override != nil:
		state.Controller, state.Expires, state.Override = ControllerOverride, override.Expires, override.Kind
		state.Percent = override.Percent
	case latest.Mode != control.ModeManual || latest.CommandPercent == nil:
		state.Controller, state.Reason = ControllerIDRAC, latest.Reason
	case latest.Reason != "":
		state.Controller, state.Reason = ControllerMaximum, latest.Reason
		state.Percent = float64(*latest.CommandPercent)
	default:
		state.Controller, state.Percent = ControllerCurve, float64(*latest.CommandPercent)
	}

	return state
}
