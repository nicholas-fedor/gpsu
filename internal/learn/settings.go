// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package learn

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// Settings say how learning proposes curves. They apply to every server
// that learns. Admins set them on the Learning page and through the API.
type Settings struct {
	// At is the time of day learning runs.
	At util.TimeOfDay `json:"at"`

	// Target is the hottest a CPU should run in degrees Celsius.
	Target float64 `json:"target"`

	// Margin keeps predictions this many degrees Celsius under the target.
	Margin float64 `json:"margin"`

	// Step is the most a curve point moves in one proposal in percentage
	// points.
	Step float64 `json:"step"`

	// WindowDays is how many days back the readings a proposal learns from
	// reach. Learning reads no further back than each reading stays.
	WindowDays int `json:"windowDays"`

	// MinWindows is the fewest steady windows a curve point needs to move.
	MinWindows int `json:"minWindows"`
}

// bound is the range one setting may take.
type bound struct {
	// name names the setting in an error.
	name string

	// unit follows each value in an error, or is "".
	unit string

	// low is its least value.
	low float64

	// high is its greatest value.
	high float64
}

// Default settings.
const (
	// defaultTarget keeps the hottest CPU at or under 70 degrees.
	defaultTarget = 70.0

	// defaultMargin keeps predictions 3 degrees under the target.
	defaultMargin = 3.0

	// defaultStep moves a curve point at most 2 percentage points a day.
	defaultStep = 2.0

	// defaultWindowDays learns from the last week of readings.
	defaultWindowDays = 7

	// defaultMinWindows is the fewest steady windows a point needs.
	defaultMinWindows = 3

	// defaultHour is the hour learning runs, 04:00.
	defaultHour = 4
)

// ErrInvalidSettings reports settings an admin may not set. Its message says
// what to fix.
var ErrInvalidSettings = errors.New("learn: invalid settings")

// Bounds of the settings.
//
//nolint:mnd // The bounds are this table's data.
var (
	// targetBound bounds the target.
	targetBound = bound{name: "the target", unit: " °C", low: 40, high: 95}

	// marginBound bounds the margin.
	marginBound = bound{name: "the margin", unit: " °C", low: 0, high: 20}

	// stepBound bounds the step.
	stepBound = bound{name: "the step", unit: "", low: 0.5, high: 10}

	// minWindowsBound bounds the fewest windows.
	minWindowsBound = bound{name: "the minimum windows", unit: "", low: 1, high: 100}

	// windowChoices are how many days back learning may read.
	windowChoices = []int{1, 3, 7, 14, 30, 60, 90}
)

// DefaultSettings returns the settings before an admin sets them. Learning
// keeps the hottest CPU 3 °C under 70 °C. It moves a point at most 2
// percentage points a day. It reads a week back and runs at 04:00.
//
// Returns:
//   - Settings: the settings.
func DefaultSettings() Settings {
	return Settings{
		At: util.TimeOfDay{Hour: defaultHour, Minute: 0}, Target: defaultTarget, Margin: defaultMargin,
		Step: defaultStep, WindowDays: defaultWindowDays, MinWindows: defaultMinWindows,
	}
}

// WindowChoices returns how many days back learning may read, fewest first.
//
// Returns:
//   - []int: the choices.
func WindowChoices() []int {
	return slices.Clone(windowChoices)
}

// check reports settings an admin may not set.
//
// Returns:
//   - error: [ErrInvalidSettings] saying what to fix.
func (s *Settings) check() error {
	values := []float64{s.Target, s.Margin, s.Step, float64(s.MinWindows)}

	for i, checked := range []bound{targetBound, marginBound, stepBound, minWindowsBound} {
		if values[i] < checked.low || values[i] > checked.high {
			return refusal.Newf(ErrInvalidSettings, "%s must be from %g%s to %g%s", checked.name, checked.low,
				checked.unit, checked.high, checked.unit)
		}
	}

	if !slices.Contains(windowChoices, s.WindowDays) {
		return refusal.Newf(ErrInvalidSettings, "choose the window from the list")
	}

	return nil
}

// describe says what the settings are for the audit log, such as "target 70
// °C · margin 3 °C · step 2 · window 7 days · minimum windows 3 · at 04:00".
//
// Returns:
//   - string: the description.
func (s *Settings) describe() string {
	return fmt.Sprintf("target %g °C · margin %g °C · step %g · window %s · minimum windows %d · at %s", s.Target,
		s.Margin, s.Step, util.Counted(s.WindowDays, "day"), s.MinWindows, s.At)
}

// window returns how far back learning reads.
//
// Returns:
//   - [time.Duration]: the window.
func (s *Settings) window() time.Duration {
	return time.Duration(s.WindowDays) * 24 * time.Hour
}
