// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package live

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// TestControlOf covers who controls the fans in each state. The failed read
// and passive mode win over a failed command. That wins over an override and
// over the reason for the command. A handoff that is due wins over them all.
func TestControlOf(t *testing.T) {
	t.Parallel()

	percent := uint8(12)
	curve := Sample{Mode: control.ModeManual, CommandPercent: &percent}
	refused := Sample{
		Mode: control.ModeManual, Reason: control.ReasonControlTemp, CommandPercent: &percent, SendError: "refused",
		Unsettled: true,
	}
	unread := refused
	unread.ReadError = "timeout"
	resent := curve
	resent.SendError = "refused"
	hot := Sample{Mode: control.ModeManual, Reason: control.ReasonControlTemp, CommandPercent: new(uint8(100))}
	maximum := Control{
		Controller: ControllerMaximum, Reason: control.ReasonControlTemp, Mode: control.ModeManual, Percent: 100,
	}
	override := &control.Override{Expires: time.Unix(60, 0), Actor: "a", Kind: control.OverrideFixed, Percent: 40}

	for name, test := range map[string]struct {
		latest   *Sample
		override *control.Override
		want     Control
	}{
		"waiting": {nil, override, Control{Controller: ControllerWaiting, Mode: control.ModeUnknown}},
		"unreadable": {
			&Sample{Mode: control.ModeAuto, ReadError: "timeout"},
			override,
			Control{Controller: ControllerUnreadable, Mode: control.ModeAuto},
		},
		"unreadable without a handoff": {
			&unread,
			override,
			Control{Controller: ControllerUnreadable, Mode: control.ModeManual, Percent: 12, Unsettled: true},
		},
		"passive": {
			&Sample{Mode: control.ModeManual, Passive: true},
			override,
			Control{Controller: ControllerPassive, Mode: control.ModeManual},
		},
		"failed": {
			&refused,
			override,
			Control{Controller: ControllerFailed, Mode: control.ModeManual, Percent: 12, Unsettled: true},
		},
		"failed resend": {
			&resent, override, Control{Controller: ControllerFailed, Mode: control.ModeManual, Percent: 12},
		},
		"unreadable after a handoff that can't be resent": {
			&Sample{Mode: control.ModeAuto, ReadError: "timeout", SendError: "timeout"},
			nil,
			Control{Controller: ControllerUnreadable, Mode: control.ModeAuto},
		},
		"override": {&curve, override, Control{
			Expires: time.Unix(60, 0), Controller: ControllerOverride, Override: control.OverrideFixed,
			Mode: control.ModeManual, Percent: 40,
		}},
		"override at the maximum": {&hot, override, maximum},
		"fixed override while the iDRAC keeps the fans": {
			&Sample{Mode: control.ModeAuto, Reason: control.ReasonOverride},
			override,
			Control{Controller: ControllerIDRAC, Reason: control.ReasonOverride, Mode: control.ModeAuto},
		},
		"idrac": {
			&Sample{Mode: control.ModeAuto, Reason: "inlet"},
			nil,
			Control{Controller: ControllerIDRAC, Reason: "inlet", Mode: control.ModeAuto},
		},
		"curve":   {&curve, nil, Control{Controller: ControllerCurve, Mode: control.ModeManual, Percent: 12}},
		"maximum": {&hot, nil, maximum},
	} {
		assert.Equal(t, test.want, ControlOf(Server{}, test.latest, test.override), name)

		// A passive server's mode and speed are what gpsu would have set.
		assert.Equal(t, Control{Controller: ControllerHandoffDue, Mode: control.ModeUnknown},
			ControlOf(Server{Passive: true, HandoffDue: true}, test.latest, test.override), name)
	}
}
