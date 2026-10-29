// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

// Trial is one way a fan control trial can run, as the web UI names it.
type Trial struct {
	// Value is its stored value such as "record".
	Value string

	// Label names it such as "Record only".
	Label string
}

// trialOff is the stored value of a trial that doesn't run.
const trialOff = "off"

// Trials are the ways a trial can run, in the order a form offers them.
// Only anticipation can alternate.
var Trials = []Trial{
	{Value: trialOff, Label: "Disabled"},
	{Value: "record", Label: "Record only"},
	{Value: "alternate", Label: "Alternate"},
	{Value: "on", Label: "Enabled"},
}

// TrialLabel names how a trial runs in the words its control uses. An empty
// trial is off.
//
// Parameters:
//   - value: the stored trial.
//
// Returns:
//   - string: its label, or the value itself when gpsu doesn't know it.
func TrialLabel(value string) string {
	if value == "" {
		value = trialOff
	}

	for _, trial := range Trials {
		if trial.Value == value {
			return trial.Label
		}
	}

	return value
}
