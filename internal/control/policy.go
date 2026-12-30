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

	// limited are all temperatures read that have a limit. It is set when
	// [Reason.Hot] is true. More than one can be at its limit.
	limited []limitedTemp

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

// limitedTemp is a temperature that has a limit.
type limitedTemp struct {
	// reason is the handoff reason at the limit.
	reason Reason

	// temp is the temperature.
	temp float64

	// limit is its limit.
	limit float64
}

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

	if reason := p.missing(readings); reason != "" {
		return Decision{
			Reason: reason, ControlTemp: control, Temp: 0, Limit: 0, Percent: 0, Handoff: true, limited: nil,
		}
	}

	limited := p.limited(readings, control)

	if first := slices.IndexFunc(limited, limitedTemp.atLimit); first >= 0 {
		return Decision{
			Reason: limited[first].reason, ControlTemp: control, Temp: limited[first].temp,
			Limit: limited[first].limit, Percent: 0, Handoff: true, limited: limited,
		}
	}

	return Decision{
		Reason: "", ControlTemp: control, Temp: 0, Limit: 0, Percent: p.Curve.Percent(control), Handoff: false,
		limited: nil,
	}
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
// missing temperature, and a temperature at or near its limit do. An override
// is a person's own choice.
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
	case p.Hysteresis < 0:
		return refusal.Newf(curve.ErrInvalid, "the hysteresis can't be negative")
	case min(p.SpreadLimit, p.HandoffInlet, p.HandoffExhaust) < 0:
		return refusal.Newf(curve.ErrInvalid, "the spread and handoff limits can't be negative")
	default:
		return nil
	}
}

// about returns the decision with another temperature at its limit as the
// reason.
//
// Parameters:
//   - reason: the reason that names the temperature.
//
// Returns:
//   - Decision: the decision about that temperature. It is unchanged when the
//     temperature isn't at its limit.
func (d Decision) about(reason Reason) Decision {
	for _, temp := range d.limited {
		if temp.reason == reason && temp.atLimit() {
			d.Reason, d.Temp, d.Limit = temp.reason, temp.temp, temp.limit
		}
	}

	return d
}

// atLimit reports whether the temperature is at or above its limit.
//
// Returns:
//   - bool: true at the limit.
func (t limitedTemp) atLimit() bool {
	return t.temp >= t.limit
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

// limited lists the temperatures read that have a limit. The first one at its
// limit gives a decision its reason.
//
// Parameters:
//   - readings: the sample.
//   - control: the control temperature. It counts only when a CPU was read.
//
// Returns:
//   - []limitedTemp: the inlet, the exhaust, and the control temperature in
//     that order. One without a reading or a limit is left out.
func (p Policy) limited(readings Readings, control float64) []limitedTemp {
	const temps = 3

	limited := make([]limitedTemp, 0, temps)

	if readings.HasInlet && p.HandoffInlet > 0 {
		limited = append(limited, limitedTemp{reason: ReasonInlet, temp: readings.Inlet, limit: p.HandoffInlet})
	}

	if readings.HasExhaust && p.HandoffExhaust > 0 {
		limited = append(limited, limitedTemp{reason: ReasonExhaust, temp: readings.Exhaust, limit: p.HandoffExhaust})
	}

	if len(readings.CPUs) > 0 {
		limited = append(limited, limitedTemp{reason: ReasonControlTemp, temp: control, limit: p.HandoffControlTemp})
	}

	return limited
}

// missing finds a reading the policy can't do without.
//
// Parameters:
//   - readings: the sample.
//
// Returns:
//   - Reason: the missing reading, or "" for none.
func (p Policy) missing(readings Readings) Reason {
	switch {
	case len(readings.CPUs) == 0:
		return ReasonNoCPU
	case p.RequireInlet && !readings.HasInlet:
		return ReasonNoInlet
	default:
		return ""
	}
}
