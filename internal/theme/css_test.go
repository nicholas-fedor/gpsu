// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestCSS covers a theme's stylesheet. It sets every token on the root
// element and the color scheme of its kind. It holds no name or credit.
// A kind gpsu does not know falls back to light.
func TestCSS(t *testing.T) {
	t.Parallel()

	gpsu, _ := BuiltinTheme(DarkID)
	resolved := gpsu.Resolve()
	sheet := string(resolved.CSS())

	assert.True(t, strings.HasPrefix(sheet, ":root {\n  --gpsu-bg: #0B0F17;\n"))
	assert.Contains(t, sheet, "  --gpsu-series-power: #F472B6;\n\n  color-scheme: dark;\n}\n")
	assert.Equal(t, len(tokens), strings.Count(sheet, "--gpsu-"))
	assert.NotContains(t, sheet, "gpsu Dark")

	resolved.Kind = "};body{display:none"
	assert.Contains(t, string(resolved.CSS()), "color-scheme: light;")
}
