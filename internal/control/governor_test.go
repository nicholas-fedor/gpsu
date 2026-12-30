// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// testLimits keep speeds within 10 to 90 percent. A speed falls at most 30
// percent a minute. A command is reasserted every minute. A handoff holds
// for two minutes. Control returns 3 degrees below a handoff temperature of
// 75.
var testLimits = Limits{
	ReassertEvery: time.Minute, HandoffHold: 2 * time.Minute,
	MinPercent: 10, MaxPercent: 90, MaxFallPerMinute: 30, ReturnMargin: 3,
}

// start is an arbitrary instant the governor tests count from.
var start = time.Date(2026, time.October, 21, 12, 0, 0, 0, time.UTC)

// speed returns a decision for a manual speed at a control temperature.
//
// Parameters:
//   - percent: the policy's speed.
//   - temp: the control temperature.
//
// Returns:
//   - Decision: the decision.
func speed(percent, temp float64) Decision {
	return Decision{Reason: "", ControlTemp: temp, Percent: percent, Handoff: false}
}

// govern runs one decision and records the command as sent when it is due.
//
// Parameters:
//   - governor: the governor.
//   - decision: the decision.
//   - at: seconds after start.
//
// Returns:
//   - Command: the command.
func govern(governor *Governor, decision Decision, at int) Command {
	now := start.Add(time.Duration(at) * time.Second)

	command := governor.Govern(decision, now)
	if command.Send {
		governor.Sent(command, now)
	}

	return command
}

// TestGovernSpeeds covers clamping, an immediate rise, and a limited fall. It
// also covers a command that is not resent until it is due.
func TestGovernSpeeds(t *testing.T) {
	t.Parallel()

	governor := NewGovernor(testLimits, 75)
	assert.Equal(t, ModeUnknown, governor.Mode())

	assert.Equal(t, Command{Mode: ModeManual, Percent: 10, Send: true}, govern(governor, speed(2, 50), 0), "clamped up")
	assert.Equal(t, Command{Mode: ModeManual, Percent: 90, Send: true}, govern(governor, speed(100, 70), 10), "rises at once, clamped down")
	assert.Equal(t, Command{Mode: ModeManual, Percent: 85, Send: true}, govern(governor, speed(20, 60), 20), "falls by 5")
	assert.Equal(t, Command{Mode: ModeManual, Percent: 80, Send: true}, govern(governor, speed(20, 60), 30))
	assert.Equal(t, Command{Mode: ModeManual, Percent: 81, Send: true}, govern(governor, speed(80.2, 60), 40), "rounded up")
	assert.Equal(t, Command{Mode: ModeManual, Percent: 81, Send: false}, govern(governor, speed(80.2, 60), 50), "unchanged, not due")
	assert.Equal(t, Command{Mode: ModeManual, Percent: 81, Send: true}, govern(governor, speed(80.2, 60), 100), "reasserted after a minute")
}

// TestGovernNotFinite covers a speed that isn't a finite number. The fans run
// at the maximum. The next good speed falls from there as usual.
func TestGovernNotFinite(t *testing.T) {
	t.Parallel()

	for _, percent := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		governor := NewGovernor(testLimits, 75)

		assert.Equal(t, Command{Mode: ModeManual, Percent: 20, Send: true}, govern(governor, speed(20, 50), 0))
		assert.Equal(t, Command{Mode: ModeManual, Percent: 90, Send: true}, govern(governor, speed(percent, 50), 10), "%g", percent)
		assert.Equal(t, Command{Mode: ModeManual, Percent: 85, Send: true}, govern(governor, speed(20, 50), 20), "%g", percent)
	}
}

// TestGovernFallRate covers the fall limit at a shorter interval. Each tick
// falls in proportion to its time. Rounding up does not slow the fall.
func TestGovernFallRate(t *testing.T) {
	t.Parallel()

	governor := NewGovernor(testLimits, 75)
	govern(governor, speed(80, 70), 0)

	assert.Equal(t, uint8(78), govern(governor, speed(20, 60), 5).Percent, "2.5 points in 5 seconds, rounded up")
	assert.Equal(t, uint8(75), govern(governor, speed(20, 60), 10).Percent)
	assert.Equal(t, uint8(73), govern(governor, speed(20, 60), 15).Percent)
	assert.Equal(t, uint8(70), govern(governor, speed(20, 60), 20).Percent, "10 points in 20 seconds")
}

// TestGovernHandoff covers a handoff from start to end. It takes effect at
// once and holds for its time. It is reasserted like any command. Control
// waits for the margin and then returns.
func TestGovernHandoff(t *testing.T) {
	t.Parallel()

	governor := NewGovernor(testLimits, 75)
	govern(governor, speed(30, 60), 0)

	handoff := Decision{Reason: ReasonControlTemp, ControlTemp: 76, Percent: 0, Handoff: true}

	assert.Equal(t, Command{Reason: ReasonControlTemp, Mode: ModeAuto, Send: true}, govern(governor, handoff, 10))
	assert.Equal(t, ModeAuto, governor.Mode())
	assert.Equal(t, Command{Reason: ReasonControlTemp, Mode: ModeAuto, Send: false}, govern(governor, speed(30, 60), 60), "held")
	assert.Equal(t, Command{Reason: ReasonControlTemp, Mode: ModeAuto, Send: true}, govern(governor, speed(30, 73), 200),
		"within the margin, so auto stays, reasserted after a minute")
	assert.Equal(t, Command{Mode: ModeManual, Percent: 30, Send: true}, govern(governor, speed(30, 72), 210), "returns")
}

// hot returns a decision for a control temperature past a handoff
// temperature of 75.
//
// Parameters:
//   - temp: the control temperature.
//
// Returns:
//   - Decision: the decision.
func hot(temp float64) Decision {
	return Decision{
		Reason: ReasonControlTemp, ControlTemp: temp, Temp: temp, Limit: 75, Percent: 0, Handoff: true,
		limited: []limitedTemp{{reason: ReasonControlTemp, temp: temp, limit: 75}},
	}
}

// TestGovernAfterOverride covers why the iDRAC keeps the fans once an override
// to iDRAC auto has ended. The override explains it for the two minutes of the
// hold. After that the temperature does, until it has fallen far enough. A new
// override explains it again. A handoff for safety keeps its own reason.
func TestGovernAfterOverride(t *testing.T) {
	t.Parallel()

	override := Decision{Reason: ReasonOverride, ControlTemp: 73, Percent: 0, Handoff: true}
	governor := NewGovernor(testLimits, 75)

	for _, step := range []struct {
		decision Decision
		reason   Reason
		mode     Mode
		at       int
	}{
		{override, ReasonOverride, ModeAuto, 0},
		{speed(20, 73), ReasonOverride, ModeAuto, 119},
		{speed(20, 73), ReasonTooWarm, ModeAuto, 120},
		{speed(20, 73), ReasonTooWarm, ModeAuto, 3600},
		{override, ReasonOverride, ModeAuto, 3610},
		{speed(20, 73), ReasonTooWarm, ModeAuto, 3620},
		{speed(20, 72), "", ModeManual, 3630},
	} {
		command := govern(governor, step.decision, step.at)
		assert.Equal(t, step.reason, command.Reason, "%+v", step.at)
		assert.Equal(t, step.mode, command.Mode, "%+v", step.at)
	}

	governor = NewGovernor(testLimits, 75)
	governor.Sent(governor.ReadFailed(start), start)

	assert.Equal(t, ReasonReadFailed, govern(governor, speed(20, 73), 120).Reason)
}

// TestGovernMaximum covers a temperature at its limit with a minute at the
// maximum before a handoff. The fans go to the maximum at once. They stay
// there through the hold and the margin. Then they fall by the step limit.
func TestGovernMaximum(t *testing.T) {
	t.Parallel()

	limits := testLimits
	limits.HandoffAfter = time.Minute

	governor := NewGovernor(limits, 75)
	govern(governor, speed(30, 60), 0)

	maximum := Command{Reason: ReasonControlTemp, Mode: ModeManual, Percent: 90, Send: true}
	assert.Equal(t, maximum, govern(governor, hot(77), 10), "maximum at once")
	assert.Equal(t, ModeManual, governor.Mode())

	maximum.Send = false
	assert.Equal(t, maximum, govern(governor, hot(80), 50), "hotter, but not for a minute yet")
	assert.Equal(t, Command{Reason: ReasonControlTemp, Mode: ModeManual, Percent: 90, Send: true},
		govern(governor, hot(77), 70), "a minute on but no hotter, reasserted")
	assert.Equal(t, maximum, govern(governor, speed(30, 74), 80), "below the limit, within the margin")
	assert.Equal(t, maximum, govern(governor, speed(30, 70), 100), "below the margin, within the hold")
	assert.Equal(t, Command{Mode: ModeManual, Percent: 75, Send: true}, govern(governor, speed(30, 70), 130),
		"the curve takes over and falls 15 in 30 seconds")
}

// TestGovernMaximumHandsOff covers a temperature that keeps rising at the
// maximum. Control goes to the iDRAC once it has had its minute. It stays
// there while the temperature is at its limit.
func TestGovernMaximumHandsOff(t *testing.T) {
	t.Parallel()

	limits := testLimits
	limits.HandoffAfter = time.Minute

	governor := NewGovernor(limits, 75)
	govern(governor, hot(76), 0)

	assert.Equal(t, Command{Reason: ReasonControlTemp, Mode: ModeAuto, Send: true}, govern(governor, hot(78), 60))
	assert.Equal(t, Command{Reason: ReasonControlTemp, Mode: ModeAuto, Send: false}, govern(governor, hot(76), 70),
		"the iDRAC keeps the fans")
	assert.Equal(t, Command{Mode: ModeManual, Percent: 30, Send: true}, govern(governor, speed(30, 72), 180),
		"after the hold and below the margin, the curve")
}

// TestGovernMaximumAnyRises covers several temperatures with limits while the
// fans run at their maximum. After a minute there, any that is at its limit
// and hotter than when the maximum began hands off. The command names it.
func TestGovernMaximumAnyRises(t *testing.T) {
	t.Parallel()

	policy := Policy{
		Aggregate: AggregateMax, Curve: curve.Curve{{Temp: 40, Percent: 10}, {Temp: 70, Percent: 80}},
		HandoffControlTemp: 75, HandoffInlet: 35, HandoffExhaust: 60,
	}
	readings := func(cpu, inlet, exhaust float64) Readings {
		return Readings{
			CPUs: []float64{cpu}, Inlet: inlet, HasInlet: inlet > 0, Exhaust: exhaust, HasExhaust: exhaust > 0,
		}
	}

	tests := map[string]struct {
		// began, later, and last are the readings at 0, 60, and 70 seconds.
		began, later, last Readings

		// handoffLater and handoffLast are the reasons for a handoff then, or
		// "" while the fans stay at their maximum.
		handoffLater, handoffLast Reason
	}{
		"none rises": {
			began: readings(78, 36, 50), later: readings(78, 36, 50), last: readings(77, 35, 50),
			handoffLater: "", handoffLast: "",
		},
		"the CPU rises behind a steady inlet": {
			began: readings(76, 36, 50), later: readings(80, 36, 50), last: readings(80, 36, 50),
			handoffLater: ReasonControlTemp, handoffLast: ReasonControlTemp,
		},
		"the CPU rises to its limit behind a steady inlet": {
			began: readings(60, 36, 50), later: readings(74, 36, 50), last: readings(75, 36, 50),
			handoffLater: "", handoffLast: ReasonControlTemp,
		},
		"the inlet rises while the CPU cools": {
			began: readings(85, 34, 50), later: readings(76, 36, 50), last: readings(76, 36, 50),
			handoffLater: ReasonInlet, handoffLast: ReasonInlet,
		},
		"the exhaust first reads later and then rises": {
			began: readings(60, 36, 0), later: readings(60, 36, 62), last: readings(60, 36, 63),
			handoffLater: "", handoffLast: ReasonExhaust,
		},
		"the exhaust first reads while none is at its limit": {
			began: readings(60, 36, 0), later: readings(60, 30, 50), last: readings(60, 30, 60),
			handoffLater: "", handoffLast: ReasonExhaust,
		},
		"a CPU reading goes missing once the iDRAC has the fans": {
			began: readings(60, 36, 50), later: readings(60, 37, 50),
			last:         Readings{CPUs: nil, Inlet: 37, HasInlet: true, Exhaust: 50, HasExhaust: true},
			handoffLater: ReasonInlet, handoffLast: ReasonNoCPU,
		},
		"the CPU cools once the iDRAC has the fans": {
			began: readings(76, 36, 50), later: readings(80, 36, 50), last: readings(70, 36, 50),
			handoffLater: ReasonControlTemp, handoffLast: ReasonInlet,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			limits := testLimits
			limits.HandoffAfter = time.Minute

			governor := NewGovernor(limits, policy.HandoffControlTemp)
			assert.Equal(t, ModeManual, govern(governor, policy.Decide(test.began), 0).Mode)

			for _, step := range []struct {
				readings Readings
				handoff  Reason
				at       int
			}{{test.later, test.handoffLater, 60}, {test.last, test.handoffLast, 70}} {
				command := govern(governor, policy.Decide(step.readings), step.at)

				if step.handoff == "" {
					assert.Equal(t, ModeManual, command.Mode, "at %d s", step.at)

					continue
				}

				assert.Equal(t, ModeAuto, command.Mode, "at %d s", step.at)
				assert.Equal(t, step.handoff, command.Reason, "at %d s", step.at)
			}
		})
	}
}

// TestGovernMaximumAtFull covers a temperature that keeps rising with the
// fans at 100 percent. The iDRAC cannot run them faster. So control stays.
func TestGovernMaximumAtFull(t *testing.T) {
	t.Parallel()

	limits := testLimits
	limits.MaxPercent, limits.HandoffAfter = 100, 0

	governor := NewGovernor(limits, 75)
	govern(governor, hot(76), 0)

	command := govern(governor, hot(85), 600)
	assert.Equal(t, Command{Reason: ReasonControlTemp, Mode: ModeManual, Percent: 100, Send: true}, command)
}

// TestGovernMaximumReadFailed covers a failed read while the fans run at
// their maximum. It hands off at once.
func TestGovernMaximumReadFailed(t *testing.T) {
	t.Parallel()

	limits := testLimits
	limits.HandoffAfter = time.Minute

	governor := NewGovernor(limits, 75)
	govern(governor, hot(76), 0)

	command := governor.ReadFailed(start.Add(10 * time.Second))
	assert.Equal(t, Command{Reason: ReasonReadFailed, Mode: ModeAuto, Send: true}, command)
}

// TestGovernResendsAfterFailure covers a command that never reached the BMC:
// it stays due until it is sent.
func TestGovernResendsAfterFailure(t *testing.T) {
	t.Parallel()

	governor := NewGovernor(testLimits, 75)

	first := governor.Govern(speed(30, 60), start)
	require.True(t, first.Send)

	again := governor.Govern(speed(30, 60), start.Add(time.Second))
	assert.True(t, again.Send, "nothing was recorded as sent")
}

// TestGovernUnsettled covers a failed command to take the fans from the
// iDRAC. It may have worked in part. The next handoff is then sent at once
// and again until it works.
func TestGovernUnsettled(t *testing.T) {
	t.Parallel()

	governor := NewGovernor(testLimits, 75)
	require.True(t, governor.ReadFailed(start).Send)

	governor.Sent(Command{Reason: ReasonReadFailed, Mode: ModeAuto}, start)
	assert.False(t, governor.ReadFailed(start.Add(time.Second)).Send, "the iDRAC has the fans")

	governor.Failed(Command{Reason: ReasonReadFailed, Mode: ModeAuto})
	assert.False(t, governor.Unsettled(), "a handoff that repeats takes nothing from the iDRAC")

	governor.Failed(Command{Mode: ModeManual, Percent: 30})
	assert.True(t, governor.Unsettled())

	again := governor.ReadFailed(start.Add(2 * time.Second))
	assert.True(t, again.Send)

	governor.Failed(again)
	assert.True(t, governor.Unsettled())

	governor.Sent(again, start.Add(3*time.Second))
	assert.False(t, governor.Unsettled())
	assert.False(t, governor.ReadFailed(start.Add(4*time.Second)).Send)
}

// TestGovernUnsettledSpeed covers a failed command while gpsu has the fans.
// The BMC may have carried it out and lost its answer. The confirmed speed is
// then sent again at once rather than at the next reassertion.
func TestGovernUnsettledSpeed(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		// failed is the command that fails.
		failed Command

		// unsettled is whether it leaves the fans in doubt.
		unsettled bool
	}{
		"handoff":        {failed: Command{Reason: ReasonNoCPU, Mode: ModeAuto}, unsettled: true},
		"another speed":  {failed: Command{Mode: ModeManual, Percent: 60}, unsettled: true},
		"the same speed": {failed: Command{Mode: ModeManual, Percent: 30}, unsettled: false},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			governor := NewGovernor(testLimits, 75)
			governor.Sent(governor.Govern(speed(30, 60), start), start)
			require.False(t, governor.Govern(speed(30, 60), start.Add(time.Second)).Send)

			governor.Failed(test.failed)
			assert.Equal(t, test.unsettled, governor.Unsettled())
			assert.Equal(t, ModeManual, governor.Mode())
			assert.Equal(t, uint8(30), governor.Percent(), "the last speed the BMC confirmed")

			again := governor.Govern(speed(30, 60), start.Add(2*time.Second))
			assert.Equal(t, test.unsettled, again.Send)

			governor.Sent(again, start.Add(2*time.Second))
			assert.False(t, governor.Unsettled())
		})
	}
}

// TestModeLastSet covers what each mode says the fans were last set to.
func TestModeLastSet(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "The fans were last set to 25%.", ModeManual.LastSet(25))
	assert.Equal(t, "The fans were last on iDRAC auto.", ModeAuto.LastSet(0))
	assert.Empty(t, ModeUnknown.LastSet(0), "no command took effect")
}

// TestReadFailed covers a failed read handing control to the iDRAC.
func TestReadFailed(t *testing.T) {
	t.Parallel()

	governor := NewGovernor(testLimits, 75)
	govern(governor, speed(30, 60), 0)

	command := governor.ReadFailed(start.Add(time.Second))
	assert.Equal(t, Command{Reason: ReasonReadFailed, Mode: ModeAuto, Send: true}, command)
}

// TestLimitsValidate covers valid limits and the sentence each rejection gives.
func TestLimitsValidate(t *testing.T) {
	t.Parallel()

	require.NoError(t, testLimits.Validate())

	const (
		speeds   = "The minimum and maximum fan speeds must be from 0 to 100%."
		finite   = "The maximum slowdown per minute and the resume margin must be finite numbers."
		handoffs = "The handoff times and the resume margin can't be negative."
	)

	for name, test := range map[string]struct {
		change func(*Limits)
		want   string
	}{
		"min above max": {
			func(l *Limits) { l.MinPercent = 95 }, "The minimum fan speed can't be above the maximum fan speed.",
		},
		"max above 100":   {func(l *Limits) { l.MaxPercent = 101 }, speeds},
		"negative min":    {func(l *Limits) { l.MinPercent = -1 }, speeds},
		"NaN min":         {func(l *Limits) { l.MinPercent = math.NaN() }, speeds},
		"NaN max":         {func(l *Limits) { l.MaxPercent = math.NaN() }, speeds},
		"no step":         {func(l *Limits) { l.MaxFallPerMinute = 0 }, "The maximum slowdown per minute must be above 0%."},
		"NaN step":        {func(l *Limits) { l.MaxFallPerMinute = math.NaN() }, finite},
		"infinite step":   {func(l *Limits) { l.MaxFallPerMinute = math.Inf(1) }, finite},
		"NaN margin":      {func(l *Limits) { l.ReturnMargin = math.NaN() }, finite},
		"negative margin": {func(l *Limits) { l.ReturnMargin = -1 }, handoffs},
		"negative hold":   {func(l *Limits) { l.HandoffHold = -time.Second }, handoffs},
		"negative after":  {func(l *Limits) { l.HandoffAfter = -time.Second }, handoffs},
		"no reassert": {
			func(l *Limits) { l.ReassertEvery = 0 }, "The time between resending the speed must be longer than zero.",
		},
	} {
		limits := testLimits
		test.change(&limits)

		err := limits.Validate()
		require.ErrorIs(t, err, ErrLimits, name)
		assert.Equal(t, test.want, refusal.Sentence(err), name)
	}
}
