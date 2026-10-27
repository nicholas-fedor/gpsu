// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package defaults

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// TestBuiltin covers the built-in defaults. They offer every built-in
// preset. They start at two hours and allow up to a day.
func TestBuiltin(t *testing.T) {
	t.Parallel()

	builtin := Builtin()
	assert.Equal(t, builtinPresets, builtin.Overrides.Presets)
	assert.Equal(t, 2*time.Hour, builtin.Overrides.Start)
	assert.Equal(t, day, builtin.Overrides.Longest)
	assert.Equal(t, time.Hour, builtin.Overrides.HandAll)
	assert.Equal(t, builtinTokens, builtin.Tokens)
	assert.False(t, builtin.Changed)
}

// TestOffered covers the choices. The longest override reaches from 1 hour to
// 7 days. Changing the result leaves the next call's choices as they were.
func TestOffered(t *testing.T) {
	t.Parallel()

	choices := Offered()
	assert.Equal(t, time.Hour, choices.Longest[0])
	assert.Equal(t, week, choices.Longest[len(choices.Longest)-1])
	assert.Equal(t, week, choices.Presets[len(choices.Presets)-1])
	assert.Equal(t, lifetimeChoices, choices.Lifetimes)
	assert.Equal(t, warningChoices, choices.Warnings)

	choices.Longest[0] = 0
	assert.Equal(t, time.Hour, Offered().Longest[0])
}

// TestLabel covers the names of minutes, hours, days, and a year.
func TestLabel(t *testing.T) {
	t.Parallel()

	for duration, want := range map[time.Duration]string{
		15 * time.Minute: "15 minutes", time.Hour: "1 hour", 90 * time.Minute: "1.5 hours", day: "24 hours",
		36 * time.Hour: "36 hours", 7 * day: "7 days", year: "1 year",
	} {
		assert.Equal(t, want, Label(duration), "%+v", duration)
	}
}
