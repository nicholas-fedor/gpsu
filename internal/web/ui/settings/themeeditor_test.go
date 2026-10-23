// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestThemeEditorPage covers the theme editor. Each palette color is a color
// field. Each check shows its state. Overrides set by hand are checked.
// Preview and Duplicate post the same form elsewhere. The preview draws in
// the theme's colors.
func TestThemeEditorPage(t *testing.T) {
	t.Parallel()

	view := ThemeEditor{
		Preview: map[string]string{"surface": "#282A36", "accent": "#BD93F9"}, Notice: "", Error: "Nothing was saved.",
		CSRFToken: "token", ID: "custom-1", Name: "Night", Kind: "dark",
		Adjusted: "gpsu raised 1 color to reach contrast: text-subtle.",
		Tabs:     []Tab{{Label: "Themes", Href: "/settings/themes", Active: true}},
		Groups:   []ColorGroup{{Name: "Base", Fields: []ColorField{{Name: "accent", Label: "Accent", Value: "#bd93f9"}}}},
		Overrides: []TokenField{
			{Token: "accent-hover", Value: "#ffb86c", On: true}, {Token: "knob", Value: "#000000", On: false},
		},
		Checks: []CheckRow{
			{Pair: "text on surface", Ratio: "11.58:1", Need: "4.5:1", State: "pass"},
			{Pair: "text-subtle on surface", Ratio: "4.50:1", Need: "4.5:1", State: "adjusted"},
			{Pair: "knob on accent", Ratio: "2.10:1", Need: "3:1", State: "fails"},
		},
	}

	html := uitest.Render(t, ThemeEditorPage(view))

	for _, part := range []string{
		"Nothing was saved.", `action="/settings/themes/custom-1"`, `name="palette.accent" value="#bd93f9"`,
		"gpsu raised 1 color to reach contrast: text-subtle.", ">Adjusted<", ">Fails<", ">Passes<",
		`name="override.accent-hover" value="on" checked`, "Advanced · 2 tokens", `name="kind" value="dark" checked`,
		`formaction="/settings/themes/custom-1/preview"`, `formaction="/settings/themes/custom-1/duplicate"`,
		`href="/settings/themes?delete=custom-1"`, `fill="#282A36"`, `fill="#BD93F9"`,
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, `name="override.knob" value="on" checked`)
}
