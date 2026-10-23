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
// and observe mode win over an override.
func TestControlOf(t *testing.T) {
	t.Parallel()

	percent := uint8(12)
	curve := Sample{Mode: control.ModeManual, CommandPercent: &percent}
	override := &control.Override{Expires: time.Unix(60, 0), Actor: "a", Kind: control.OverrideFixed, Percent: 40}

	for name, test := range map[string]struct {
		latest   Sample
		override *control.Override
		want     Control
		ok       bool
	}{
		"waiting":    {Sample{}, nil, Control{Controller: ControllerWaiting}, false},
		"unreadable": {Sample{ReadError: "timeout"}, override, Control{Controller: ControllerUnreadable}, true},
		"observe":    {Sample{Observe: true}, override, Control{Controller: ControllerObserve}, true},
		"override": {curve, override, Control{
			Expires: time.Unix(60, 0), Controller: ControllerOverride, Override: control.OverrideFixed, Percent: 40,
		}, true},
		"idrac": {
			Sample{Mode: control.ModeAuto, Reason: "inlet"},
			nil,
			Control{Controller: ControllerIDRAC, Reason: "inlet"},
			true,
		},
		"curve": {curve, nil, Control{Controller: ControllerCurve, Percent: 12}, true},
		"maximum": {
			Sample{Mode: control.ModeManual, Reason: control.ReasonControlTemp, CommandPercent: new(uint8(100))},
			nil,
			Control{Controller: ControllerMaximum, Reason: control.ReasonControlTemp, Percent: 100},
			true,
		},
	} {
		assert.Equal(t, test.want, ControlOf(&test.latest, test.ok, test.override), name)
	}
}
