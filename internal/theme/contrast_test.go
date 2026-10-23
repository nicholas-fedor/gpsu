// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"maps"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/color"
)

// TestChecks covers the check list. Every foreground is checked once. Each
// check runs after the checks of its backgrounds. Each ratio is one WCAG
// 2.2 asks for.
func TestChecks(t *testing.T) {
	t.Parallel()

	checked := map[Token]bool{}

	for _, check := range Checks() {
		assert.False(t, checked[check.Foreground], "checked once: %s", check.Foreground)

		for _, background := range check.Backgrounds {
			assert.True(t, background.Known(), "%+v", background)
		}

		assert.Contains(t, []float64{TextRatio, GraphicRatio}, check.Ratio)
		checked[check.Foreground] = true
	}

	for i, check := range checks {
		for _, later := range checks[i+1:] {
			assert.NotContains(t, check.Backgrounds, later.Foreground,
				"%s is fixed after %s, which sits on it", later.Foreground, check.Foreground)
		}
	}
}

// TestFix covers raising contrast. A failing color moves until it passes.
// A passing color stays. An overridden color stays even
// when it fails, and its result says so.
func TestFix(t *testing.T) {
	t.Parallel()

	colors := gpsuColors(Light)
	colors[TextSubtle] = color.RGB{R: 0xC0, G: 0xC0, B: 0xC0}
	colors[TextMuted] = color.RGB{R: 0xD0, G: 0xD0, B: 0xD0}

	overridden := Colors{TextMuted: colors[TextMuted]}

	before := maps.Clone(colors)
	fix(colors, overridden)

	for token, c := range colors {
		if token == TextSubtle {
			assert.NotEqual(t, before[token], c, "the subtle text moved")

			continue
		}

		assert.Equal(t, before[token], c, "%+v", token)
	}

	results := evaluate(colors, overridden)
	require.Len(t, results, len(checks))

	for _, result := range results {
		switch result.Check.Foreground {
		case TextMuted:
			assert.False(t, result.Passes())
			assert.True(t, result.Overridden)
			assert.Equal(t, SurfaceMuted, result.Against, "the darkest background is the worst")
		default:
			assert.True(t, result.Passes(), "%+v", result.Check.Foreground)
			assert.False(t, result.Overridden)
		}
	}
}
