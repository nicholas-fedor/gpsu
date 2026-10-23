// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package defaults

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// TestBuiltin covers the built-in defaults. Under the usual cap they offer
// every built-in preset and start at two hours. A lower cap drops the
// presets past it. The start then falls back to the longest one left.
func TestBuiltin(t *testing.T) {
	t.Parallel()

	usual := Builtin(day)
	assert.Equal(t, builtinPresets, usual.Overrides.Presets)
	assert.Equal(t, 2*time.Hour, usual.Overrides.Start)
	assert.Equal(t, day, usual.Overrides.Longest)
	assert.Equal(t, time.Hour, usual.Overrides.HandAll)
	assert.Equal(t, builtinTokens, usual.Tokens)
	assert.False(t, usual.Changed)

	low := Builtin(90 * time.Minute)
	assert.Equal(t, []time.Duration{30 * time.Minute, time.Hour}, low.Overrides.Presets)
	assert.Equal(t, time.Hour, low.Overrides.Start)
}

// TestChoicesUnder covers the choices under a cap. Presets past the cap are
// left out. The cap itself is a choice of the longest override. That holds
// even when it is not a preset.
func TestChoicesUnder(t *testing.T) {
	t.Parallel()

	choices := ChoicesUnder(36 * time.Hour)
	assert.Equal(t, day, choices.Presets[len(choices.Presets)-1])
	assert.Equal(t, 36*time.Hour, choices.Longest[len(choices.Longest)-1])
	assert.Equal(t, lifetimeChoices, choices.Lifetimes)
	assert.Equal(t, warningChoices, choices.Warnings)

	assert.Equal(t, day, ChoicesUnder(day).Longest[len(ChoicesUnder(day).Longest)-1])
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
