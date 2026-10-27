// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"fmt"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/util"
)

// LearningSettings configure how learning proposes curves. Fields left out
// take their defaults. Learning itself is turned on per server in gpsu.
type LearningSettings struct {
	// Target is the hottest a CPU should run in degrees Celsius.
	Target *float64 `json:"target,omitempty" yaml:"target,omitempty"`

	// Margin keeps predictions this far under the target.
	Margin *float64 `json:"margin,omitempty" yaml:"margin,omitempty"`

	// Step is the most a curve point moves in one proposal. It is a
	// percentage.
	Step *float64 `json:"step,omitempty" yaml:"step,omitempty"`

	// Window is how far back the readings a proposal learns from reach.
	Window *time.Duration `json:"window,omitempty" yaml:"window,omitempty"`

	// MinWindows is the fewest steady windows a curve point needs to move.
	MinWindows *int `json:"minWindows,omitempty" yaml:"minWindows,omitempty"`

	// At is the time of day learning runs. One example is "04:00".
	At string `json:"at,omitempty" yaml:"at,omitempty"`
}

// Learning is the resolved configuration of learning.
type Learning struct {
	// Target is the hottest a CPU should run in degrees Celsius.
	Target float64

	// Margin keeps predictions this far under the target.
	Margin float64

	// Step is the most a curve point moves in one proposal. It is a
	// percentage.
	Step float64

	// Window is how far back the readings a proposal learns from reach.
	Window time.Duration

	// At is the time of day learning runs.
	At util.TimeOfDay

	// MinWindows is the fewest steady windows a curve point needs to move.
	MinWindows int
}

// learningBound is the range one learning setting may take.
type learningBound struct {
	// name names the setting.
	name string

	// low is its least value.
	low float64

	// high is its greatest value.
	high float64
}

// Learning defaults.
const (
	// DefaultLearningTarget keeps the hottest CPU at or under 70 degrees.
	DefaultLearningTarget = 70.0

	// DefaultLearningMargin keeps predictions 3 degrees under the target.
	DefaultLearningMargin = 3.0

	// DefaultLearningStep moves a curve point at most 2 percent a day.
	DefaultLearningStep = 2.0

	// DefaultLearningWindow learns from the last week of readings.
	DefaultLearningWindow = 7 * 24 * time.Hour

	// DefaultLearningMinWindows is the fewest steady windows a point needs.
	DefaultLearningMinWindows = 3

	// DefaultLearningAt is the time of day learning runs.
	DefaultLearningAt = "04:00"

	// minLearningWindow is the shortest window learning reads.
	minLearningWindow = time.Hour

	// maxLearningWindow is the longest window learning reads. That is as long
	// as admins may keep every reading.
	maxLearningWindow = 90 * 24 * time.Hour
)

// Bounds of the learning settings. Each number is named by the setting it
// bounds.
//
//nolint:mnd // The bounds are this table's data.
var (
	// targetBound bounds the target.
	targetBound = learningBound{name: "learning.target", low: 40, high: 95}

	// marginBound bounds the margin.
	marginBound = learningBound{name: "learning.margin", low: 0, high: 20}

	// stepBound bounds the step.
	stepBound = learningBound{name: "learning.step", low: 0.5, high: 10}

	// minWindowsBound bounds the fewest windows.
	minWindowsBound = learningBound{name: "learning.minWindows", low: 1, high: 100}
)

// errLearningAt reports a time of day that cannot be read.
var errLearningAt = errors.New(`learning.at must be a time of day such as "04:00"`)

// Resolve applies the defaults and checks the learning settings. Learning
// reads no further back than every reading is kept, whatever the window.
//
// Returns:
//   - Learning: the resolved settings.
//   - error: [ErrInvalidSetting] for a value out of bounds or a time of day
//     that cannot be read.
func (l LearningSettings) Resolve() (Learning, error) {
	resolved := Learning{
		Target: DefaultLearningTarget, Margin: DefaultLearningMargin, Step: DefaultLearningStep,
		Window: DefaultLearningWindow, MinWindows: DefaultLearningMinWindows, At: util.TimeOfDay{},
	}

	for bound, value := range map[learningBound]*float64{
		targetBound: l.Target, marginBound: l.Margin, stepBound: l.Step,
	} {
		err := bound.check(value)
		if err != nil {
			return Learning{}, err
		}
	}

	resolved.Target, resolved.Margin, resolved.Step = orDefault(l.Target, resolved.Target),
		orDefault(l.Margin, resolved.Margin), orDefault(l.Step, resolved.Step)

	if l.MinWindows != nil {
		err := minWindowsBound.check(new(float64(*l.MinWindows)))
		if err != nil {
			return Learning{}, err
		}

		resolved.MinWindows = *l.MinWindows
	}

	if l.Window != nil {
		if *l.Window < minLearningWindow || *l.Window > maxLearningWindow {
			return Learning{}, fmt.Errorf("%w: learning.window must be from %s to %s",
				ErrInvalidSetting, minLearningWindow, maxLearningWindow)
		}

		resolved.Window = *l.Window
	}

	at := l.At
	if at == "" {
		at = DefaultLearningAt
	}

	clock, err := util.ParseTimeOfDay(at)
	if err != nil {
		return Learning{}, fmt.Errorf("%w: %w", ErrInvalidSetting, errLearningAt)
	}

	resolved.At = clock

	return resolved, nil
}

// check reports a value out of the bound.
//
// Parameters:
//   - value: the value, or nil when left out.
//
// Returns:
//   - error: [ErrInvalidSetting] for a value out of the bound.
func (b learningBound) check(value *float64) error {
	if value != nil && (*value < b.low || *value > b.high) {
		return fmt.Errorf("%w: %s must be from %g to %g", ErrInvalidSetting, b.name, b.low, b.high)
	}

	return nil
}

// orDefault returns a value left out as its default.
//
// Parameters:
//   - value: the value, or nil.
//   - fallback: the default.
//
// Returns:
//   - float64: the value or the default.
func orDefault(value *float64, fallback float64) float64 {
	if value == nil {
		return fallback
	}

	return *value
}
