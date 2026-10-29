// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// TestEditsApply covers each kind of edit. A value replaces a setting. A
// value with nothing set returns it to its default. An edit left out keeps
// the setting. The name stays as given.
func TestEditsApply(t *testing.T) {
	t.Parallel()

	settings := config.Server{
		Name: "old", Host: "h", Username: "u", Template: "quiet", Hysteresis: new(1.0),
		Interval: new(time.Minute), CipherSuites: []uint8{3},
		Limits: config.LimitOverrides{MinPercent: new(20.0), HandoffHold: new(time.Hour)},
	}
	privilege, passive := "user", true

	edits := Edits{
		Privilege: &privilege, Passive: &passive, Hysteresis: &Value[float64]{Set: nil},
		Interval: &Value[time.Duration]{Set: new(30 * time.Second)}, Timeout: &Value[time.Duration]{Set: new(time.Second)},
		CipherSuites: &Value[[]uint8]{Set: nil},
		Limits: LimitEdits{
			MinPercent: &Value[float64]{Set: nil}, MaxPercent: &Value[float64]{Set: new(90.0)},
			ReturnMargin: &Value[float64]{Set: new(5.0)},
		},
	}
	edits.apply(&settings, "r730xd")

	assert.Equal(t, config.Server{
		Name: "r730xd", Host: "h", Username: "u", Template: "quiet", Privilege: "user", Passive: true,
		Interval: new(30 * time.Second), Timeout: new(time.Second),
		Limits: config.LimitOverrides{HandoffHold: new(time.Hour), MaxPercent: new(90.0), ReturnMargin: new(5.0)},
	}, settings)
}

// TestTrialEditsApply covers anticipation and the inlet hold. A trial
// replaces the stored one. A value with nothing set returns to its default.
// An edit left out keeps the setting.
func TestTrialEditsApply(t *testing.T) {
	t.Parallel()

	settings := config.Server{
		Anticipation: config.AnticipationSettings{Trial: "record", Ramp: new(6.0), Lead: new(2 * time.Minute)},
		InletHold:    config.InletHoldSettings{Trial: "record", Hold: new(time.Hour)},
	}

	edits := Edits{
		Anticipation: AnticipationEdits{Trial: new("on"), Ramp: &Value[float64]{Set: nil}, Lead: nil},
		InletHold:    InletHoldEdits{Trial: nil, Hold: &Value[time.Duration]{Set: new(10 * time.Minute)}},
	}
	edits.apply(&settings, "r730xd")

	assert.Equal(t, config.AnticipationSettings{Trial: "on", Ramp: nil, Lead: new(2 * time.Minute)}, settings.Anticipation)
	assert.Equal(t, config.InletHoldSettings{Trial: "record", Hold: new(10 * time.Minute)}, settings.InletHold)
}

// TestSensorEditsApply covers the sensor selectors. Replacing one keeps the
// others at their current values. A server with no selectors of its own
// starts from the defaults. Returning to the defaults drops them. A zero
// selector reads no sensor.
func TestSensorEditsApply(t *testing.T) {
	t.Parallel()

	number := uint8(4)
	settings := config.Server{}

	(&Edits{Sensors: SensorEdits{Inlet: &control.Selector{Number: &number}}}).apply(&settings, "r730xd")

	want := control.DefaultSensors()
	want.Inlet = control.Selector{Number: &number}
	assert.Equal(t, &want, settings.Sensors)

	(&Edits{Sensors: SensorEdits{Exhaust: &control.Selector{}}}).apply(&settings, "r730xd")

	want.Exhaust = control.Selector{}
	assert.Equal(t, &want, settings.Sensors, "the inlet edited before stays")

	(&Edits{Sensors: SensorEdits{Defaults: true}}).apply(&settings, "r730xd")
	assert.Nil(t, settings.Sensors)

	cpus := []control.Selector{{Number: &number}}
	(&Edits{Sensors: SensorEdits{Defaults: true, CPUs: cpus}}).apply(&settings, "r730xd")

	want = control.DefaultSensors()
	want.CPUs = cpus
	assert.Equal(t, &want, settings.Sensors)
}
