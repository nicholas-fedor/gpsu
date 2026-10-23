// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package defaults

import (
	"fmt"
	"slices"
	"strconv"
	"time"
)

// Defaults are the choices forms offer and start with. They are the ones
// that apply now.
type Defaults struct {
	// Tokens are the API token choices.
	Tokens Tokens `json:"tokens"`

	// Overrides are the override choices.
	Overrides Overrides `json:"overrides"`

	// Changed reports that an admin changed the built-in defaults.
	Changed bool `json:"-"`
}

// Overrides are the choices of an override's duration.
type Overrides struct {
	// Presets are the durations a form offers in order from the shortest.
	Presets []time.Duration `json:"presets"`

	// Start is the preset a form starts with.
	Start time.Duration `json:"start"`

	// Longest is the longest an override may last.
	Longest time.Duration `json:"longest"`

	// HandAll is how long handing every server to the iDRAC at once lasts.
	HandAll time.Duration `json:"handAll"`
}

// Tokens are the choices of an API token's lifetime.
type Tokens struct {
	// Lifetimes are the lifetimes a form offers in order from the shortest.
	Lifetimes []time.Duration `json:"lifetimes"`

	// Start is the lifetime a form starts with.
	Start time.Duration `json:"start"`

	// Warning is how close to its end a token stands out.
	Warning time.Duration `json:"warning"`
}

// Choices are what an admin may pick each default from.
type Choices struct {
	// Presets are the override presets an admin may offer.
	Presets []time.Duration

	// Longest are the longest overrides an admin may allow.
	Longest []time.Duration

	// Lifetimes are the token lifetimes an admin may offer.
	Lifetimes []time.Duration

	// Warnings are the expiry warnings an admin may set.
	Warnings []time.Duration
}

// Lengths of time.
const (
	// day is 24 hours.
	day = 24 * time.Hour

	// week is 7 days.
	week = 7 * day

	// month is 30 days.
	month = 30 * day

	// quarter is 90 days.
	quarter = 90 * day

	// year is 365 days.
	year = 365 * day
)

// Choices an admin picks from in order from the shortest.
var (
	// presetChoices are the override presets an admin may offer.
	presetChoices = []time.Duration{
		15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour, 8 * time.Hour,
		12 * time.Hour, day, 2 * day, 3 * day, week,
	}

	// lifetimeChoices are the token lifetimes an admin may offer.
	lifetimeChoices = []time.Duration{day, week, month, quarter, 2 * quarter, year}

	// warningChoices are the expiry warnings an admin may set.
	warningChoices = []time.Duration{day, 3 * day, week, 2 * week, month}
)

// Built-in defaults.
var (
	// builtinPresets are the override presets offered unless an admin
	// changes them.
	builtinPresets = []time.Duration{30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour, 8 * time.Hour, day}

	// builtinStart is the override preset a form starts with.
	builtinStart = 2 * time.Hour

	// builtinHandAll is how long handing every server to the iDRAC lasts.
	builtinHandAll = time.Hour

	// builtinTokens are the API token choices unless an admin changes them.
	builtinTokens = Tokens{Lifetimes: []time.Duration{week, month, quarter, year}, Start: quarter, Warning: week}
)

// Builtin returns the built-in defaults under a cap on the longest override.
//
// Parameters:
//   - longest: the longest an override may last. It comes from the
//     configuration.
//
// Returns:
//   - Defaults: the defaults.
func Builtin(longest time.Duration) Defaults {
	presets := upTo(builtinPresets, longest)

	return Defaults{
		Overrides: Overrides{
			Presets: presets, Start: startOf(presets, builtinStart), Longest: longest, HandAll: builtinHandAll,
		},
		Tokens: Tokens{
			Lifetimes: slices.Clone(builtinTokens.Lifetimes), Start: builtinTokens.Start,
			Warning: builtinTokens.Warning,
		},
		Changed: false,
	}
}

// ChoicesUnder returns what an admin may pick each default from under a cap
// on the longest override.
//
// Parameters:
//   - longest: the longest an override may last. It comes from the
//     configuration.
//
// Returns:
//   - Choices: the choices.
func ChoicesUnder(longest time.Duration) Choices {
	limits := upTo(presetChoices, longest)
	if !slices.Contains(limits, longest) {
		limits = append(limits, longest)
	}

	return Choices{
		Presets: upTo(presetChoices, longest), Longest: limits, Lifetimes: slices.Clone(lifetimeChoices),
		Warnings: slices.Clone(warningChoices),
	}
}

// Label names a duration as a person would. Examples are "2 hours" and
// "90 days".
//
// Parameters:
//   - duration: the duration.
//
// Returns:
//   - string: the name.
func Label(duration time.Duration) string {
	switch {
	case duration == year:
		return "1 year"
	case duration >= 2*day && duration%day == 0:
		return strconv.Itoa(int(duration/day)) + " days"
	case duration < time.Hour:
		return fmt.Sprintf("%d minutes", int(duration.Minutes()))
	case duration == time.Hour:
		return "1 hour"
	default:
		return strconv.FormatFloat(duration.Hours(), 'f', -1, 64) + " hours"
	}
}

// startOf returns the preset a form starts with. It is the wanted one when
// offered. Otherwise it is the longest preset shorter than that. Failing
// that, it is the shortest.
//
// Parameters:
//   - presets: the presets in order from the shortest.
//   - wanted: the preset wanted.
//
// Returns:
//   - [time.Duration]: the preset, or 0 without any.
func startOf(presets []time.Duration, wanted time.Duration) time.Duration {
	if len(presets) == 0 {
		return 0
	}

	start := presets[0]

	for _, preset := range presets {
		if preset <= wanted {
			start = preset
		}
	}

	return start
}

// upTo returns the durations no longer than a cap.
//
// Parameters:
//   - durations: the durations in order from the shortest.
//   - longest: the cap.
//
// Returns:
//   - []time.Duration: the durations kept.
func upTo(durations []time.Duration, longest time.Duration) []time.Duration {
	kept := make([]time.Duration, 0, len(durations))

	for _, duration := range durations {
		if duration <= longest {
			kept = append(kept, duration)
		}
	}

	return kept
}
