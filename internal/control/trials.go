// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/forecast"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// Trial is how a fan control trial runs beside the curve.
type Trial string

// Anticipation ramps the fans shortly before load that a forecast expects.
// The heatsinks then start cooler, and the CPUs peak lower.
type Anticipation struct {
	// Trial is how it runs.
	Trial Trial

	// Ramp is how many points it adds to the curve's speed for each 10 W of
	// load expected. It adds at most 20 points.
	Ramp float64

	// Lead is how long before the load starts the ramp begins.
	Lead time.Duration
}

// InletHold keeps the inlet temperature that the inlet offsets read until a
// new reading lasts. An inlet that flickers by a degree then leaves the fans
// alone. The limits always read the inlet itself.
type InletHold struct {
	// Trial is how it runs. It can't alternate.
	Trial Trial

	// Hold is how long a new inlet reading must last before the offsets read
	// it.
	Hold time.Duration
}

// trials applies the policy's hysteresis and the trials beside it. It keeps
// their state between ticks.
type trials struct {
	// inlet keeps the inlet hold's state.
	inlet inletState

	// ramp keeps anticipation's state.
	ramp rampState

	// live holds the control temperature for the speed gpsu sets.
	live hold

	// tried holds the control temperature for the speed the trials would
	// set.
	tried hold
}

// inletState is the inlet a hold lets the offsets read.
type inletState struct {
	// since is when the waiting reading first came.
	since time.Time

	// used is the inlet the offsets read.
	used float64

	// waiting is a reading that differs from used.
	waiting float64

	// holding reports that used is set.
	holding bool

	// pending reports that waiting is set.
	pending bool
}

// rampState follows load that anticipation ramps for.
type rampState struct {
	// last is when power was last read.
	last time.Time

	// tracked is the start of the occurrence being ramped for.
	tracked time.Time

	// baseline is the recent power outside expected load. A 5-minute average
	// smooths it.
	baseline float64

	// base is the baseline when the tracked occurrence's window opened.
	base float64

	// confirmSum is the sum of the power readings that confirm the tracked
	// occurrence's load.
	confirmSum float64

	// confirmCount is how many readings confirmSum holds.
	confirmCount int

	// hasBaseline reports that baseline is set.
	hasBaseline bool

	// hasBase reports that base is set.
	hasBase bool

	// canceled reports that the tracked occurrence's load didn't come.
	canceled bool

	// checked reports that the tracked occurrence's load was checked.
	checked bool
}

// Trials.
const (
	// TrialOff runs nothing. An empty trial is off too.
	TrialOff Trial = "off"

	// TrialRecord decides and records the speed the trial would set. It
	// changes nothing.
	TrialRecord Trial = "record"

	// TrialAlternate applies anticipation to every other expected load. The
	// loads it skips show what it changes.
	TrialAlternate Trial = "alternate"

	// TrialOn applies the trial.
	TrialOn Trial = "on"
)

// Bounds of the trials.
const (
	// mostRamp is the most points anticipation adds, whatever load it
	// expects.
	mostRamp = 20

	// rampWatts is the load each point of [Anticipation.Ramp] answers.
	rampWatts = 10

	// mostLead is the longest lead.
	mostLead = 30 * time.Minute

	// mostHold is the longest inlet hold.
	mostHold = 24 * time.Hour

	// confirmAfter is how long after expected load starts it must have come.
	// Power must by then average above the baseline by half the expected
	// rise. Otherwise the ramp stops.
	confirmAfter = 90 * time.Second

	// confirmSpan is how long before that check the power it averages
	// begins. One low reading in the middle of load then can't stop a ramp.
	confirmSpan = 30 * time.Second

	// baselineTau smooths the power that load is compared against.
	baselineTau = 5 * time.Minute

	// halfRise splits an expected rise in half.
	halfRise = 2
)

// Trial errors.
var (
	// errTrial reports a trial that isn't off, record, alternate, or on.
	errTrial = errors.New("must be off, record, alternate, or on")

	// errAlternateHold reports an inlet hold set to alternate.
	errAlternateHold = errors.New("the inlet hold can't alternate. It holds across loads")

	// errRamp reports a ramp outside 0 to 10 points per 10 W.
	errRamp = errors.New("the ramp must be above 0 and at most 10 points per 10 W")

	// errLead reports a lead outside 0 to 30 minutes.
	errLead = errors.New("the lead must be 0 to 30 minutes")

	// errHold reports an inlet hold outside 0 to 24 hours.
	errHold = errors.New("the hold must be above 0 and at most 24 hours")
)

// Validate checks anticipation's settings.
//
// Returns:
//   - error: what to fix, or nil.
func (a Anticipation) Validate() error {
	switch {
	case !a.Trial.valid():
		return fmt.Errorf("anticipation: %w", errTrial)
	case !a.Trial.Runs():
		return nil
	case a.Ramp <= 0 || !util.Within(a.Ramp, 0, rampWatts):
		return fmt.Errorf("anticipation: %w", errRamp)
	case a.Lead < 0 || a.Lead > mostLead:
		return fmt.Errorf("anticipation: %w", errLead)
	default:
		return nil
	}
}

// Validate checks the inlet hold's settings.
//
// Returns:
//   - error: what to fix, or nil.
func (h InletHold) Validate() error {
	switch {
	case !h.Trial.valid():
		return fmt.Errorf("inlet hold: %w", errTrial)
	case h.Trial == TrialAlternate:
		return fmt.Errorf("inlet hold: %w", errAlternateHold)
	case !h.Trial.Runs():
		return nil
	case h.Hold <= 0 || h.Hold > mostHold:
		return fmt.Errorf("inlet hold: %w", errHold)
	default:
		return nil
	}
}

// Runs reports whether a trial does anything.
//
// Returns:
//   - bool: false for off or empty.
func (t Trial) Runs() bool {
	return t != "" && t != TrialOff
}

// valid reports whether a trial is one gpsu knows.
//
// Returns:
//   - bool: true for empty, off, record, alternate, or on.
func (t Trial) valid() bool {
	switch t {
	case "", TrialOff, TrialRecord, TrialAlternate, TrialOn:
		return true
	default:
		return false
	}
}

// anticipate returns the points anticipation would add at a tick. It adds
// nothing when anticipation doesn't run.
//
// Parameters:
//   - settings: anticipation's settings.
//   - expected: the forecast, or nil for none.
//   - sample: the tick's sample.
//
// Returns:
//   - float64: the points.
//   - bool: true when an alternating trial applies to this occurrence.
func (t *trials) anticipate(settings Anticipation, expected *forecast.Forecast, sample *Sample) (float64, bool) {
	if !settings.Trial.Runs() {
		return 0, false
	}

	var power *float64

	if sample.Power != nil {
		power = new(float64(sample.Power.Current))
	}

	return t.ramp.points(settings, expected, sample.Time, power)
}

// apply reads the curve for a decision through the hysteresis and runs the
// trials. It sets the sample's decision to the one gpsu acts on. A trial on,
// or anticipation on an alternate load it applies to, changes that decision.
// When a trial runs, the sample also gets the speed with every running trial
// applied. A handoff runs no trial.
//
// Parameters:
//   - cfg: the controller's configuration.
//   - policy: the policy that decided.
//   - expected: the load a forecast expects, or nil for none.
//   - sample: the tick's sample. Its decision, trial speed, and ramps are set.
//   - decision: the policy's decision.
func (t *trials) apply(cfg *Config, policy *Policy, expected *forecast.Forecast, sample *Sample, decision Decision) {
	sample.Trial, sample.Ramp, sample.Expected = nil, nil, nil

	points, chosen := t.anticipate(cfg.Anticipation, expected, sample)

	if decision.Handoff {
		sample.Decision = t.live.apply(policy, decision, 0)
		t.tried.apply(policy, decision, 0)

		return
	}

	shift := t.inletShift(cfg.InletHold, policy, sample)

	liveShift := 0.0
	if cfg.InletHold.Trial == TrialOn {
		liveShift = shift
	}

	live := t.live.apply(policy, decision, liveShift)

	if cfg.Anticipation.Trial.Runs() {
		applied := 0.0
		if cfg.Anticipation.Trial == TrialOn || (cfg.Anticipation.Trial == TrialAlternate && chosen) {
			applied = points
			live.Percent = math.Min(live.Percent+points, maxPercent)
		}

		sample.Ramp, sample.Expected = &applied, &points
	}

	sample.Decision = live

	if cfg.Anticipation.Trial.Runs() || cfg.InletHold.Trial.Runs() {
		tried := t.tried.apply(policy, decision, shift)

		sample.Trial = new(math.Min(tried.Percent+points, maxPercent))
	}
}

// inletShift returns how many degrees the inlet hold moves the control
// temperature the curve reads. It moves nothing when the hold doesn't run or
// the inlet didn't read.
//
// Parameters:
//   - settings: the inlet hold's settings.
//   - policy: the policy whose inlet offsets apply.
//   - sample: the tick's sample.
//
// Returns:
//   - float64: the degrees.
func (t *trials) inletShift(settings InletHold, policy *Policy, sample *Sample) float64 {
	if !settings.Trial.Runs() || !sample.Readings.HasInlet {
		return 0
	}

	held := t.inlet.read(settings.Hold, sample.Readings.Inlet, sample.Time)

	return policy.InletOffsets.Offset(held) - policy.InletOffsets.Offset(sample.Readings.Inlet)
}

// read returns the inlet the offsets read under a hold. The first reading
// is used at once. A different reading is used once it has lasted the hold.
//
// Parameters:
//   - hold: how long a new reading must last.
//   - inlet: the inlet reading.
//   - now: the tick's time.
//
// Returns:
//   - float64: the inlet the offsets read.
func (s *inletState) read(hold time.Duration, inlet float64, now time.Time) float64 {
	switch {
	case !s.holding:
		s.used, s.holding, s.pending = inlet, true, false
	case inlet == s.used:
		s.pending = false
	case !s.pending || inlet != s.waiting:
		s.waiting, s.since, s.pending = inlet, now, true
	case now.Sub(s.since) >= hold:
		s.used, s.pending = inlet, false
	default:
	}

	return s.used
}

// confirm checks that an occurrence's load came. It averages the power read
// in the 30 s before 90 s after the start. At 90 s it stops the ramp when
// that average is below the baseline by more than half the expected rise.
// Without a baseline or a reading in those 30 s, the ramp goes on.
//
// Parameters:
//   - occurrence: the tracked occurrence.
//   - now: the tick's time.
//   - power: the power reading, or nil.
func (s *rampState) confirm(occurrence forecast.Occurrence, now time.Time, power *float64) {
	at := occurrence.Start.Add(confirmAfter)

	if power != nil && !now.Before(at.Add(-confirmSpan)) && now.Before(at) {
		s.confirmSum += *power
		s.confirmCount++
	}

	if now.Before(at) {
		return
	}

	s.checked = true

	if s.hasBase && s.confirmCount > 0 {
		s.canceled = s.confirmSum/float64(s.confirmCount) < s.base+occurrence.Event.Rise/halfRise
	}
}

// follow updates the baseline outside expected load.
//
// Parameters:
//   - now: the tick's time.
//   - power: the power reading, or nil.
func (s *rampState) follow(now time.Time, power *float64) {
	if power == nil {
		return
	}

	if !s.hasBaseline {
		s.baseline, s.hasBaseline, s.last = *power, true, now

		return
	}

	elapsed := now.Sub(s.last).Seconds()

	s.baseline += (1 - math.Exp(-elapsed/baselineTau.Seconds())) * (*power - s.baseline)

	s.last = now
}

// points returns how many points anticipation adds now. It ramps from the
// lead before expected load until the load usually ends. It checks once, 90
// s after the load's start, that the load came. Power over the 30 s before
// must average above the baseline by half the expected rise. Otherwise the
// ramp stops for that occurrence. Nothing stops it after the check. A
// missing power reading never stops a ramp.
//
// Parameters:
//   - settings: anticipation's settings.
//   - expected: the forecast, or nil for none.
//   - now: the tick's time.
//   - power: the power reading, or nil.
//
// Returns:
//   - float64: the points.
//   - bool: true when an alternating trial applies to this occurrence.
func (s *rampState) points(
	settings Anticipation, expected *forecast.Forecast, now time.Time, power *float64,
) (float64, bool) {
	occurrence, found := expected.At(now, settings.Lead)
	if !found {
		s.follow(now, power)

		s.tracked = time.Time{}

		return 0, false
	}

	if !occurrence.Start.Equal(s.tracked) {
		s.tracked, s.canceled, s.checked = occurrence.Start, false, false
		s.base, s.hasBase = s.baseline, s.hasBaseline
		s.confirmSum, s.confirmCount = 0, 0
	}

	if !s.checked {
		s.confirm(occurrence, now, power)
	}

	if s.canceled {
		return 0, false
	}

	return math.Min(settings.Ramp*occurrence.Event.Rise/rampWatts, mostRamp), occurrence.Index%2 == 0
}
