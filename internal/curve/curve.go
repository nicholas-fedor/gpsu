// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package curve

import (
	"errors"
	"fmt"
)

// Point is one point of a curve.
type Point struct {
	// Temp is the control temperature, in degrees Celsius.
	Temp float64 `json:"temp" yaml:"temp"`

	// Percent is the fan speed at Temp, in percent of full speed.
	Percent float64 `json:"percent" yaml:"percent"`
}

// Curve is a fan curve: points in increasing temperature order.
type Curve []Point

// Step adds an offset to a value at or below UpTo, and above the previous
// step's UpTo.
type Step struct {
	// UpTo is the step's upper bound, inclusive.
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
//   - temp: the control temperature, in degrees Celsius.
//
// Returns:
//   - float64: the fan speed, in percent.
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
// increasing temperatures. Its speeds lie from 0 to 100 percent and never fall
// as the temperature rises.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (c Curve) Validate() error {
	if len(c) < minPoints {
		return fmt.Errorf("%w: %d points, need at least %d", ErrInvalid, len(c), minPoints)
	}

	for i, point := range c {
		if point.Percent < MinPercent || point.Percent > MaxPercent {
			return fmt.Errorf("%w: point %d is %g percent, outside 0 to 100", ErrInvalid, i, point.Percent)
		}

		if i == 0 {
			continue
		}

		previous := c[i-1]
		if point.Temp <= previous.Temp {
			return fmt.Errorf("%w: point %d at %g degrees does not follow %g degrees",
				ErrInvalid, i, point.Temp, previous.Temp)
		}

		if point.Percent < previous.Percent {
			return fmt.Errorf("%w: point %d lowers the speed from %g to %g percent",
				ErrInvalid, i, previous.Percent, point.Percent)
		}
	}

	return nil
}

// Offset returns the offset of the first step whose bound the value does not
// exceed. Above every bound, it returns the last step's offset. An empty list
// adds nothing.
//
// Parameters:
//   - value: the input, such as the inlet temperature.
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

// Validate checks a step list: strictly increasing bounds.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (s Steps) Validate() error {
	for i := 1; i < len(s); i++ {
		if s[i].UpTo <= s[i-1].UpTo {
			return fmt.Errorf("%w: step %d at %g does not follow %g", ErrInvalid, i, s[i].UpTo, s[i-1].UpTo)
		}
	}

	return nil
}
