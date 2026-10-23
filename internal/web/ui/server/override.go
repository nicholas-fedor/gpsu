// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

// OverrideForm is the form that asks for an override.
type OverrideForm struct {
	// Server is the server's name.
	Server string

	// Percent is the speed the form starts with.
	Percent string

	// MinPercent is the slowest speed allowed.
	MinPercent string

	// Durations are the durations offered.
	Durations []DurationOption

	// CanFixed offers a fixed speed.
	CanFixed bool

	// CanHandOff offers a hand-off to the iDRAC.
	CanHandOff bool
}

// DurationOption is one duration an override form offers.
type DurationOption struct {
	// Value is its value. An example is "2h0m0s".
	Value string

	// Label names it. An example is "2 hours".
	Label string

	// Selected marks the one the form starts with.
	Selected bool
}

// ActiveOverride is a server's override in effect.
type ActiveOverride struct {
	// Label says what it does. An example is "Fixed at 40%".
	Label string

	// Ends says when it ends.
	Ends string

	// By names who set it, or is "" for a role that may not see it.
	By string

	// CanEnd offers to end it early.
	CanEnd bool
}

// OverrideConfirm asks to confirm an override before it is set.
type OverrideConfirm struct {
	// Question asks it. An example is "Set r730xd's fans to 40% for 2 hours?".
	Question string

	// Detail says what follows.
	Detail string

	// Kind is the override's kind.
	Kind string

	// Percent is its speed.
	Percent string

	// Duration is its duration.
	Duration string

	// Action names the confirming button.
	Action string
}
