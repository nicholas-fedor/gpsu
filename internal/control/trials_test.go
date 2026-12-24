// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"maps"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/forecast"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// noon is 2026-10-28 at noon UTC.
var noon = time.Date(2026, time.October, 28, 12, 0, 0, 0, time.UTC)

// noonJob expects 40 W at noon UTC for 8 minutes.
var noonJob = &forecast.Forecast{Events: []forecast.Event{
	{Start: 12 * time.Hour, Length: 8 * time.Minute, Rise: 40, Days: 5},
}}

// testConfig returns a valid configuration on the quiet template with no
// trial running.
//
// Returns:
//   - Config: the configuration.
func testConfig() Config {
	policy, err := Template(TemplateQuiet)
	if err != nil {
		panic(err)
	}

	return Config{
		Name: "r730xd", PCIeCooling: "", Sensors: DefaultSensors(), Policy: policy,
		Limits: Limits{
			ReassertEvery: time.Minute, HandoffHold: 2 * time.Minute, HandoffAfter: time.Minute, MinPercent: 10,
			MaxPercent: 100, MaxFallPerMinute: 30, ReturnMargin: 3,
		},
		Interval: 5 * time.Second, Anticipation: Anticipation{}, InletHold: InletHold{}, Passive: false,
	}
}

// TestTrialValidate covers the trials' settings. Off needs nothing else.
// A running anticipation needs a ramp and a lead in range. A running inlet
// hold needs a hold in range and can't alternate. An unknown trial is
// refused.
func TestTrialValidate(t *testing.T) {
	t.Parallel()

	const ramp = "The anticipation ramp must be above 0 and at most 10 points per 10 W."

	for _, tc := range []struct {
		name string
		want string
		a    Anticipation
		h    InletHold
	}{
		{name: "empty", a: Anticipation{}, h: InletHold{}, want: ""},
		{name: "off", a: Anticipation{Trial: TrialOff}, h: InletHold{Trial: TrialOff}, want: ""},
		{
			name: "running", a: Anticipation{Trial: TrialAlternate, Ramp: 4, Lead: time.Minute},
			h: InletHold{Trial: TrialRecord, Hold: 30 * time.Minute}, want: "",
		},
		{
			name: "unknown", a: Anticipation{Trial: "sometimes"}, h: InletHold{},
			want: "Anticipation must be off, record, alternate, or on.",
		},
		{name: "no ramp", a: Anticipation{Trial: TrialOn, Ramp: 0, Lead: time.Minute}, h: InletHold{}, want: ramp},
		{name: "NaN ramp", a: Anticipation{Trial: TrialOn, Ramp: math.NaN(), Lead: time.Minute}, h: InletHold{}, want: ramp},
		{name: "huge ramp", a: Anticipation{Trial: TrialOn, Ramp: 11, Lead: time.Minute}, h: InletHold{}, want: ramp},
		{
			name: "long lead", a: Anticipation{Trial: TrialOn, Ramp: 4, Lead: time.Hour}, h: InletHold{},
			want: "The anticipation lead time must be 0 to 30 minutes.",
		},
		{
			name: "unknown hold", a: Anticipation{}, h: InletHold{Trial: "sometimes"},
			want: "The inlet hold must be off, record, or on.",
		},
		{
			name: "alternate hold", a: Anticipation{}, h: InletHold{Trial: TrialAlternate, Hold: time.Minute},
			want: "The inlet hold can't alternate. It holds across loads.",
		},
		{
			name: "no hold", a: Anticipation{}, h: InletHold{Trial: TrialOn, Hold: 0},
			want: "The inlet hold time must be above 0 and at most 24 hours.",
		},
	} {
		cfg := testConfig()
		cfg.Anticipation, cfg.InletHold = tc.a, tc.h

		err := cfg.Validate()
		if tc.want == "" {
			require.NoError(t, err, tc.name)

			continue
		}

		require.ErrorIs(t, err, ErrConfig, tc.name)
		assert.Equal(t, tc.want, refusal.Sentence(err), tc.name)
	}
}

// TestInletStateRead covers the inlet a hold lets the offsets read. The
// first reading is used at once. A new reading waits for the hold. A flicker
// back starts the wait again.
func TestInletStateRead(t *testing.T) {
	t.Parallel()

	var state inletState

	hold := 10 * time.Minute

	assert.InDelta(t, 21, state.read(hold, 21, noon), 1e-9, "the first is used")
	assert.InDelta(t, 21, state.read(hold, 22, noon.Add(time.Minute)), 1e-9, "a new reading waits")
	assert.InDelta(t, 21, state.read(hold, 21, noon.Add(2*time.Minute)), 1e-9, "it flickers back")
	assert.InDelta(t, 21, state.read(hold, 22, noon.Add(3*time.Minute)), 1e-9, "the wait starts again")
	assert.InDelta(t, 21, state.read(hold, 22, noon.Add(12*time.Minute)), 1e-9, "nine minutes isn't ten")
	assert.InDelta(t, 22, state.read(hold, 22, noon.Add(13*time.Minute)), 1e-9, "it lasted the hold")
}

// TestRampPoints covers anticipation's ramp around a noon job of 40 W.
//   - Before the lead it adds nothing.
//   - From the lead it adds 4 points per 10 W.
//   - Load that came keeps the ramp until the job usually ends.
//   - Load that hasn't come 90 s after the start stops it for that day.
//     [TestRampConfirm] covers that check.
//   - A missing power reading never stops it.
//   - A large expected load adds at most 20 points.
func TestRampPoints(t *testing.T) {
	t.Parallel()

	settings := Anticipation{Trial: TrialOn, Ramp: 4, Lead: time.Minute}
	watts := func(value float64) *float64 { return &value }

	var came rampState

	points, _ := came.points(settings, noonJob, noon.Add(-2*time.Minute), watts(175))
	assert.Zero(t, points, "before the lead")

	points, _ = came.points(settings, noonJob, noon.Add(-time.Minute), watts(175))
	assert.InDelta(t, 16, points, 1e-9, "from the lead")

	points, _ = came.points(settings, noonJob, noon.Add(2*time.Minute), watts(212))
	assert.InDelta(t, 16, points, 1e-9, "the load came")

	points, _ = came.points(settings, noonJob, noon.Add(8*time.Minute), watts(176))
	assert.Zero(t, points, "the job usually ended")

	var missed rampState

	missed.points(settings, noonJob, noon.Add(-2*time.Minute), watts(175))
	missed.points(settings, noonJob, noon.Add(time.Minute), watts(176))

	points, _ = missed.points(settings, noonJob, noon.Add(90*time.Second), watts(180))
	assert.Zero(t, points, "less than half the rise 90 s in")

	points, _ = missed.points(settings, noonJob, noon.Add(3*time.Minute), watts(230))
	assert.Zero(t, points, "a stopped ramp stays stopped for that occurrence")

	var blind rampState

	points, _ = blind.points(settings, noonJob, noon.Add(2*time.Minute), nil)
	assert.InDelta(t, 16, points, 1e-9, "no power reading")

	big := &forecast.Forecast{Events: []forecast.Event{{Start: 12 * time.Hour, Length: time.Hour, Rise: 300, Days: 4}}}

	var capped rampState

	points, _ = capped.points(settings, big, noon, nil)
	assert.InDelta(t, 20, points, 1e-9, "at most 20 points")

	_, today := capped.points(settings, noonJob, noon, nil)
	_, tomorrow := capped.points(settings, noonJob, noon.Add(24*time.Hour), nil)
	assert.NotEqual(t, today, tomorrow, "alternate days differ")
}

// TestRampConfirm covers the check that a noon job of 40 W came. A
// baseline of 175 W needs the power from 60 s to 90 s after noon to average
// at least 195 W.
//   - A low reading after the check doesn't stop the ramp.
//   - A low reading within those 30 s is averaged with the rest.
//   - An average below 195 W stops the ramp. Load later doesn't restart it.
//   - Without a reading in those 30 s, the ramp goes on.
func TestRampConfirm(t *testing.T) {
	t.Parallel()

	settings := Anticipation{Trial: TrialOn, Ramp: 4, Lead: time.Minute}

	for _, tc := range []struct {
		watts  map[time.Duration]float64
		name   string
		points float64
	}{
		{
			name:   "a dip after the check",
			watts:  map[time.Duration]float64{65 * time.Second: 215, 75 * time.Second: 214, 85 * time.Second: 216, 3 * time.Minute: 176},
			points: 16,
		},
		{
			name:   "a dip within the check",
			watts:  map[time.Duration]float64{65 * time.Second: 215, 75 * time.Second: 176, 85 * time.Second: 215, 3 * time.Minute: 214},
			points: 16,
		},
		{
			name:   "too little load",
			watts:  map[time.Duration]float64{65 * time.Second: 180, 75 * time.Second: 182, 85 * time.Second: 185, 3 * time.Minute: 230},
			points: 0,
		},
		{
			name:   "no reading within the check",
			watts:  map[time.Duration]float64{40 * time.Second: 176, 3 * time.Minute: 176},
			points: 16,
		},
	} {
		var state rampState

		state.points(settings, noonJob, noon.Add(-2*time.Minute), new(175.0))

		for _, after := range slices.Sorted(maps.Keys(tc.watts)) {
			state.points(settings, noonJob, noon.Add(after), new(tc.watts[after]))
		}

		points, _ := state.points(settings, noonJob, noon.Add(4*time.Minute), new(214.0))
		assert.InDelta(t, tc.points, points, 1e-9, tc.name)
	}
}

// TestTrialsApply covers how each trial changes the speed gpsu sets and the
// one it records during a noon job, with an inlet that rose to 22 °C a
// minute ago.
//   - With no trial, nothing is recorded.
//   - Record changes nothing but records the trials' speed.
//   - On adds the ramp and the held inlet's offset to the speed gpsu sets.
//   - Alternate adds the ramp only on its chosen occurrences.
//   - A handoff runs no trial.
func TestTrialsApply(t *testing.T) {
	t.Parallel()

	policy := &Policy{
		Curve:        curve.Curve{{Temp: 50, Percent: 10}, {Temp: 70, Percent: 50}},
		InletOffsets: curve.Steps{{UpTo: 21, Add: 10}, {UpTo: 24, Add: 15}},
	}
	decision := Decision{Reason: "", ControlTemp: 60, Temp: 0, Limit: 0, Percent: 30, Handoff: false}
	sampleAt := func(at time.Time, inlet float64) *Sample {
		return &Sample{
			Time: at, Power: &dcmi.PowerReading{Current: 215}, Readings: Readings{CPUs: []float64{45}, Inlet: inlet, HasInlet: true},
		}
	}
	run := func(a Anticipation, h InletHold, at time.Time) *Sample {
		cfg := testConfig()
		cfg.Anticipation, cfg.InletHold = a, h

		var state trials

		state.apply(&cfg, policy, noonJob, sampleAt(at.Add(-time.Minute), 21), decision)

		sample := sampleAt(at, 22)
		state.apply(&cfg, policy, noonJob, sample, Decision{Reason: "", ControlTemp: 65, Temp: 0, Limit: 0, Percent: 40, Handoff: false})

		return sample
	}
	ramp := Anticipation{Trial: TrialOn, Ramp: 4, Lead: time.Minute}
	hold := InletHold{Trial: TrialOn, Hold: 30 * time.Minute}

	none := run(Anticipation{}, InletHold{}, noon)
	assert.InDelta(t, 40, none.Decision.Percent, 1e-9)
	assert.Nil(t, none.Trial)
	assert.Nil(t, none.Ramp)

	recorded := run(Anticipation{Trial: TrialRecord, Ramp: 4, Lead: time.Minute},
		InletHold{Trial: TrialRecord, Hold: 30 * time.Minute}, noon)
	assert.InDelta(t, 40, recorded.Decision.Percent, 1e-9, "record changes nothing")
	require.NotNil(t, recorded.Trial)
	assert.InDelta(t, 30+16, *recorded.Trial, 1e-9, "the held inlet takes 5 degrees off. The ramp adds 16")
	require.NotNil(t, recorded.Ramp)
	assert.Zero(t, *recorded.Ramp)
	require.NotNil(t, recorded.Expected)
	assert.InDelta(t, 16, *recorded.Expected, 1e-9, "the load was expected but not ramped for")

	on := run(ramp, hold, noon)
	assert.InDelta(t, 30+16, on.Decision.Percent, 1e-9)
	assert.InDelta(t, 65, on.Decision.ControlTemp, 1e-9, "the limits read the inlet itself")
	assert.InDelta(t, 16, *on.Ramp, 1e-9)

	alternate := Anticipation{Trial: TrialAlternate, Ramp: 4, Lead: time.Minute}
	today, tomorrow := run(alternate, InletHold{}, noon), run(alternate, InletHold{}, noon.Add(24*time.Hour))
	assert.InDelta(t, 16, *today.Ramp+*tomorrow.Ramp, 1e-9, "one of two days gets the ramp")
	assert.InDelta(t, 56, *today.Trial, 1e-9, "the trials' speed always has it")

	cfg := testConfig()
	cfg.Anticipation = ramp

	var state trials

	handoff := sampleAt(noon, 22)
	state.apply(&cfg, policy, noonJob, handoff, Decision{Reason: ReasonNoCPU, ControlTemp: 0, Temp: 0, Limit: 0, Percent: 0, Handoff: true})
	assert.True(t, handoff.Decision.Handoff)
	assert.Nil(t, handoff.Trial)
	assert.Nil(t, handoff.Ramp)
	assert.Nil(t, handoff.Expected)
}
