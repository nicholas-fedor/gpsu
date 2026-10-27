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

	// longestChoices are the longest overrides an admin may allow: 1 hour to
	// 7 days. An override then never outlasts a week of neglect.
	longestChoices = []time.Duration{
		time.Hour, 2 * time.Hour, 4 * time.Hour, 8 * time.Hour, 12 * time.Hour, day,
		2 * day, 3 * day, week,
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

	// builtinLongest is the longest an override may last unless an admin
	// changes it.
	builtinLongest = day

	// builtinHandAll is how long handing every server to the iDRAC lasts.
	builtinHandAll = time.Hour

	// builtinTokens are the API token choices unless an admin changes them.
	builtinTokens = Tokens{Lifetimes: []time.Duration{week, month, quarter, year}, Start: quarter, Warning: week}
)

// Builtin returns the built-in defaults.
//
// Returns:
//   - Defaults: the defaults.
func Builtin() Defaults {
	return Defaults{
		Overrides: Overrides{
			Presets: slices.Clone(builtinPresets), Start: builtinStart, Longest: builtinLongest,
			HandAll: builtinHandAll,
		},
		Tokens: Tokens{
			Lifetimes: slices.Clone(builtinTokens.Lifetimes), Start: builtinTokens.Start,
			Warning: builtinTokens.Warning,
		},
		Changed: false,
	}
}

// Offered returns what an admin may pick each default from.
//
// Returns:
//   - Choices: the choices.
func Offered() Choices {
	return Choices{
		Presets: slices.Clone(presetChoices), Longest: slices.Clone(longestChoices),
		Lifetimes: slices.Clone(lifetimeChoices), Warnings: slices.Clone(warningChoices),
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
