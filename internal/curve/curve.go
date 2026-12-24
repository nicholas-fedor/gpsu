// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package curve

import (
	"errors"
	"math"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// Point is one point of a curve.
type Point struct {
	// Temp is the control temperature in degrees Celsius.
	Temp float64 `json:"temp" yaml:"temp"`

	// Percent is the fan speed at Temp in percent of full speed.
	Percent float64 `json:"percent" yaml:"percent"`
}

// Curve is a fan curve: points in increasing temperature order.
type Curve []Point

// Step adds an offset to a value at or below UpTo and above the previous
// step's UpTo.
type Step struct {
	// UpTo is the step's inclusive upper bound.
	UpTo float64 `json:"upTo" yaml:"upTo"`

	// Add is the offset for values in the step.
	Add float64 `json:"add" yaml:"add"`
}

// Steps is a list of steps in increasing UpTo order.
type Steps []Step

// Fan speed limits.
const (
	// MinPercent is the lowest fan speed.
	MinPercent = 0

	// MaxPercent is the highest fan speed.
	MaxPercent = 100

	// minPoints is the fewest points a curve needs.
	minPoints = 2
)

// ErrInvalid reports a curve or step list that cannot be used.
var ErrInvalid = errors.New("curve: invalid")

// Percent returns the fan speed for a control temperature. It interpolates
// linearly between points. Beyond the ends, it holds the first or last
// point's speed.
//
// Parameters:
//   - temp: the control temperature in degrees Celsius.
//
// Returns:
//   - float64: the fan speed in percent.
func (c Curve) Percent(temp float64) float64 {
	if len(c) == 0 {
		return MaxPercent
	}

	if temp <= c[0].Temp {
		return c[0].Percent
	}

	for i := 1; i < len(c); i++ {
		if temp <= c[i].Temp {
			low, high := c[i-1], c[i]
			fraction := (temp - low.Temp) / (high.Temp - low.Temp)

			return low.Percent + fraction*(high.Percent-low.Percent)
		}
	}

	return c[len(c)-1].Percent
}

// Validate checks a curve. It needs at least two points and strictly
// increasing, finite temperatures. Its speeds lie from 0 to 100 percent and
// never fall as the temperature rises.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (c Curve) Validate() error {
	if len(c) < minPoints {
		return refusal.Newf(ErrInvalid, "%d points, need at least %d", len(c), minPoints)
	}

	for i, point := range c {
		if !util.Finite(point.Temp) {
			return refusal.Newf(ErrInvalid, "point %d needs a finite temperature", i+1)
		}

		if !util.Within(point.Percent, MinPercent, MaxPercent) {
			return refusal.Newf(ErrInvalid, "point %d is %g percent, outside 0 to 100", i+1, point.Percent)
		}

		if i == 0 {
			continue
		}

		previous := c[i-1]
		if point.Temp <= previous.Temp {
			return refusal.Newf(ErrInvalid,
				"point %d at %g degrees does not follow %g degrees", i+1, point.Temp, previous.Temp)
		}

		if point.Percent < previous.Percent {
			return refusal.Newf(ErrInvalid,
				"point %d lowers the speed from %g to %g percent", i+1, previous.Percent, point.Percent)
		}
	}

	return nil
}

// Offset returns the offset of the first step whose bound the value does not
// exceed. Above every bound, it returns the last step's offset. An empty list
// adds nothing.
//
// Parameters:
//   - value: the input such as the inlet temperature.
//
// Returns:
//   - float64: the offset.
func (s Steps) Offset(value float64) float64 {
	for _, step := range s {
		if value <= step.UpTo {
			return step.Add
		}
	}

	if len(s) == 0 {
		return 0
	}

	return s[len(s)-1].Add
}

// Validate checks a step list. It needs finite numbers and strictly increasing
// bounds.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (s Steps) Validate() error {
	previous := math.Inf(-1)

	for i, step := range s {
		if !util.Finite(step.UpTo, step.Add) {
			return refusal.Newf(ErrInvalid, "step %d needs a finite bound and offset", i+1)
		}

		if step.UpTo <= previous {
			return refusal.Newf(ErrInvalid, "step %d at %g does not follow %g", i+1, step.UpTo, previous)
		}

		previous = step.UpTo
	}

	return nil
}
