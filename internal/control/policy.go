// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"fmt"
	"math"
	"slices"

	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// Policy decides a fan speed from one set of readings.
//
// The control temperature is the CPU aggregate plus the inlet offset. The
// speed is the curve at that temperature. The policy decides a handoff when
// the control temperature, the inlet, or the exhaust reaches its limit. The
// [Governor] then runs the fans at their maximum first. The policy also
// decides a handoff when a required reading is missing.
type Policy struct {
	// Aggregate combines the CPU temperatures.
	Aggregate Aggregate `json:"aggregate" yaml:"aggregate"`

	// Curve maps the control temperature to a fan speed.
	Curve curve.Curve `json:"curve" yaml:"curve"`

	// InletOffsets add degrees to the control temperature by inlet
	// temperature.
	InletOffsets curve.Steps `json:"inletOffsets" yaml:"inletOffsets"`

	// SpreadLimit switches an average to the hottest CPU when the CPUs differ
	// by more than this many degrees. Zero never switches.
	SpreadLimit float64 `json:"spreadLimit" yaml:"spreadLimit"`

	// Hysteresis holds the control temperature the curve reads until the
	// control temperature moves more than this many degrees from it. It
	// keeps the fans from following every flicker of the readings. Zero
	// follows every change. The limits always read the control temperature
	// itself.
	Hysteresis float64 `json:"hysteresis" yaml:"hysteresis"`

	// HandoffControlTemp is the control temperature's limit. At or above it
	// the fans run at their maximum or go to the iDRAC.
	HandoffControlTemp float64 `json:"handoffControlTemp" yaml:"handoffControlTemp"`

	// HandoffInlet is the inlet temperature's limit. At or above it the fans
	// run at their maximum or go to the iDRAC. Zero means no limit.
	HandoffInlet float64 `json:"handoffInlet" yaml:"handoffInlet"`

	// HandoffExhaust is the exhaust temperature's limit. At or above it the
	// fans run at their maximum or go to the iDRAC. Zero means no limit.
	HandoffExhaust float64 `json:"handoffExhaust" yaml:"handoffExhaust"`

	// RequireInlet hands control to the iDRAC when the inlet reading is
	// missing.
	RequireInlet bool `json:"requireInlet" yaml:"requireInlet"`

	// TruncateAverage drops the fraction of an average as an integer
	// division does.
	TruncateAverage bool `json:"truncateAverage" yaml:"truncateAverage"`
}

// Aggregate is how CPU temperatures combine into one.
type Aggregate string

// Readings are one sample of the temperatures a policy uses in degrees
// Celsius.
type Readings struct {
	// CPUs are the processor temperatures.
	CPUs []float64

	// Inlet is the inlet temperature. It is valid when HasInlet is true.
	Inlet float64

	// Exhaust is the exhaust temperature. It is valid when HasExhaust is true.
	Exhaust float64

	// HasInlet reports a valid inlet reading.
	HasInlet bool

	// HasExhaust reports a valid exhaust reading.
	HasExhaust bool
}

// Decision is what a policy decided for one set of readings.
type Decision struct {
	// Reason explains a handoff. It is empty when the policy set a speed.
	Reason Reason

	// ControlTemp is the control temperature when the CPUs were read.
	ControlTemp float64

	// Temp is the temperature that reached Limit. It is set when
	// [Reason.Hot] is true.
	Temp float64

	// Limit is the limit Temp reached. It is set when [Reason.Hot] is true.
	Limit float64

	// Percent is the fan speed when Handoff is false.
	Percent float64

	// Handoff reports that the policy cannot set a speed. For a hot reason
	// the governor runs the fans at their maximum before it hands off.
	Handoff bool
}

// Reason explains a handoff to the iDRAC or a maximum speed.
type Reason string

// CPU aggregates.
const (
	// AggregateMax uses the hottest CPU.
	AggregateMax Aggregate = "max"

	// AggregateAverage uses the average of the CPUs. It uses the hottest when
	// they differ by more than the spread limit.
	AggregateAverage Aggregate = "average"
)

// Handoff reasons. They are metric label values. The set must stay fixed.
const (
	// ReasonNoCPU means no CPU temperature was read.
	ReasonNoCPU Reason = "no_cpu_reading"

	// ReasonNoInlet means a required inlet temperature was not read.
	ReasonNoInlet Reason = "no_inlet_reading"

	// ReasonControlTemp means the control temperature reached its limit.
	ReasonControlTemp Reason = "control_temperature"

	// ReasonInlet means the inlet temperature reached its limit.
	ReasonInlet Reason = "inlet_temperature"

	// ReasonExhaust means the exhaust temperature reached its limit.
	ReasonExhaust Reason = "exhaust_temperature"
)

// Decide returns the fan speed or a handoff for one set of readings.
//
// Parameters:
//   - readings: the sample.
//
// Returns:
//   - Decision: the speed or the handoff and its reason.
func (p Policy) Decide(readings Readings) Decision {
	control := p.controlTemp(readings)

	reason, temp, limit := p.checkLimits(readings, control)
	if reason != "" {
		return Decision{Reason: reason, ControlTemp: control, Temp: temp, Limit: limit, Percent: 0, Handoff: true}
	}

	return Decision{
		Reason: "", ControlTemp: control, Temp: 0, Limit: 0, Percent: p.Curve.Percent(control), Handoff: false,
	}
}

// Excess returns how far past its limit the temperature that set the reason
// is.
//
// Returns:
//   - float64: the degrees past the limit, or zero for a reason that isn't
//     hot.
func (d Decision) Excess() float64 {
	return d.Temp - d.Limit
}

// Hot reports whether the reason is a temperature at its limit.
//
// Returns:
//   - bool: true for the control temperature, the inlet, or the exhaust.
func (r Reason) Hot() bool {
	switch r {
	case ReasonControlTemp, ReasonInlet, ReasonExhaust:
		return true
	default:
		return false
	}
}

// Protects reports whether the reason keeps the server safe. A failed read, a
// missing temperature, and a temperature at its limit do. An override is a
// person's own choice.
//
// Returns:
//   - bool: false for an override and for no reason.
func (r Reason) Protects() bool {
	return r != "" && r != ReasonOverride
}

// Temperature names the temperature the reason is about.
//
// Returns:
//   - string: the name such as "inlet temperature", or "" when the reason
//     isn't about one.
func (r Reason) Temperature() string {
	switch r {
	case ReasonNoCPU:
		return "CPU temperature"
	case ReasonControlTemp:
		return "control temperature"
	case ReasonInlet, ReasonNoInlet:
		return "inlet temperature"
	case ReasonExhaust:
		return "exhaust temperature"
	default:
		return ""
	}
}

// Validate checks the policy's curve, steps, aggregate, and limits.
//
// Returns:
//   - error: [curve.ErrInvalid] describing the first problem.
func (p Policy) Validate() error {
	err := p.Curve.Validate()
	if err != nil {
		return fmt.Errorf("curve: %w", err)
	}

	err = p.InletOffsets.Validate()
	if err != nil {
		return fmt.Errorf("inlet offsets: %w", err)
	}

	switch {
	case !util.Finite(p.HandoffControlTemp, p.HandoffInlet, p.HandoffExhaust, p.SpreadLimit, p.Hysteresis):
		return refusal.Newf(curve.ErrInvalid, "every limit must be a finite number")
	case p.Aggregate != AggregateMax && p.Aggregate != AggregateAverage:
		return refusal.Newf(curve.ErrInvalid, "aggregate %q is not %q or %q",
			p.Aggregate, AggregateMax, AggregateAverage)
	case p.HandoffControlTemp <= p.Curve[0].Temp:
		return refusal.Newf(curve.ErrInvalid, "the handoff temperature %g is not above the curve's first point",
			p.HandoffControlTemp)
	case p.negative():
		return refusal.Newf(curve.ErrInvalid, "limits cannot be negative")
	default:
		return nil
	}
}

// checkLimits finds a missing reading or a temperature at its limit.
//
// Parameters:
//   - readings: the sample.
//   - control: the control temperature.
//
// Returns:
//   - reason: why the policy can't set a speed, or "" when it can.
//   - temp: the temperature at its limit, or zero for none.
//   - limit: the limit it reached, or zero for none.
//
//nolint:nonamedreturns // Same-type returns need names.
func (p Policy) checkLimits(readings Readings, control float64) (reason Reason, temp, limit float64) {
	switch {
	case len(readings.CPUs) == 0:
		return ReasonNoCPU, 0, 0
	case p.RequireInlet && !readings.HasInlet:
		return ReasonNoInlet, 0, 0
	case atLimit(readings.HasInlet, readings.Inlet, p.HandoffInlet):
		return ReasonInlet, readings.Inlet, p.HandoffInlet
	case atLimit(readings.HasExhaust, readings.Exhaust, p.HandoffExhaust):
		return ReasonExhaust, readings.Exhaust, p.HandoffExhaust
	case control >= p.HandoffControlTemp:
		return ReasonControlTemp, control, p.HandoffControlTemp
	default:
		return "", 0, 0
	}
}

// controlTemp combines the CPU temperatures and adds the inlet's offset.
//
// Parameters:
//   - readings: the sample.
//
// Returns:
//   - float64: the control temperature, or zero without a CPU temperature.
func (p Policy) controlTemp(readings Readings) float64 {
	if len(readings.CPUs) == 0 {
		return 0
	}

	control := p.cpuTemp(readings.CPUs)
	if readings.HasInlet {
		control += p.InletOffsets.Offset(readings.Inlet)
	}

	return control
}

// cpuTemp combines the CPU temperatures with the policy's aggregate.
//
// Parameters:
//   - cpus: at least one CPU temperature.
//
// Returns:
//   - float64: the combined temperature.
func (p Policy) cpuTemp(cpus []float64) float64 {
	hottest := slices.Max(cpus)
	if p.Aggregate == AggregateMax {
		return hottest
	}

	if p.SpreadLimit > 0 && hottest-slices.Min(cpus) > p.SpreadLimit {
		return hottest
	}

	var sum float64

	for _, temp := range cpus {
		sum += temp
	}

	average := sum / float64(len(cpus))
	if p.TruncateAverage {
		return math.Trunc(average)
	}

	return average
}

// negative reports a limit or a margin below zero.
//
// Returns:
//   - bool: true when the spread limit, a handoff limit, or the hysteresis is
//     negative.
func (p Policy) negative() bool {
	return p.SpreadLimit < 0 || p.HandoffInlet < 0 || p.HandoffExhaust < 0 || p.Hysteresis < 0
}

// atLimit reports a valid reading at or above a limit. A zero limit never
// triggers.
//
// Parameters:
//   - valid: whether the reading is valid.
//   - reading: the reading.
//   - limit: the limit, or zero for none.
//
// Returns:
//   - bool: true when the reading reaches the limit.
func atLimit(valid bool, reading, limit float64) bool {
	return valid && limit > 0 && reading >= limit
}
