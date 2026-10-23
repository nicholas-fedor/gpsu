// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/color"
)

// validTheme returns a small theme that passes validation.
//
// Returns:
//   - Theme: the theme.
func validTheme() Theme {
	return Theme{
		Palette: Palette{
			RoleSurface: color.RGB{R: 0x28, G: 0x2A, B: 0x36}, RoleText: color.RGB{R: 0xF8, G: 0xF8, B: 0xF2},
			RoleAccent: color.RGB{R: 0xBD, G: 0x93, B: 0xF9},
		},
		Overrides: nil,
		Credit:    &Credit{Author: "Someone", License: "MIT", Copyright: "Copyright (c) 2026 Someone", URL: "https://example.com"},
		ID:        "", Name: "Night", Kind: Dark, Source: Added,
	}
}

// TestResolve covers resolving a theme. Every check passes after gpsu
// fixes what falls short. A raised palette color is reported from its own
// value. A color derived from it is not. An override is kept exactly.
func TestResolve(t *testing.T) {
	t.Parallel()

	night := validTheme()
	night.Palette[RoleText] = color.RGB{R: 0x50, G: 0x50, B: 0x60}
	night.Overrides = Colors{AccentHover: color.RGB{R: 0xCA, G: 0xA8, B: 0xFA}}

	resolved := night.Resolve()
	assert.Equal(t, Dark, resolved.Kind)
	assert.Equal(t, color.RGB{R: 0xCA, G: 0xA8, B: 0xFA}, resolved.Colors[AccentHover])
	raised := map[Token]Adjustment{}
	for _, adjustment := range resolved.Adjusted {
		raised[adjustment.Token] = adjustment
	}

	require.Contains(t, raised, Text, "the dim text was raised")
	assert.Equal(t, color.RGB{R: 0x50, G: 0x50, B: 0x60}, raised[Text].From)
	assert.Equal(t, resolved.Colors[Text], raised[Text].To)
	assert.NotContains(t, raised, SurfaceMuted, "a color that follows the text is not counted")
	assert.NotContains(t, raised, AccentHover, "an override is never changed")

	for _, adjustment := range resolved.Raised() {
		assert.Contains(t, []Token{Text, Accent, OK, Warn, Critical, Info}, adjustment.Token)
	}

	assert.Contains(t, resolved.Raised(), raised[Text])

	for _, result := range resolved.Results {
		assert.True(t, result.Passes(), "%s at %.2f", result.Check.Foreground, result.Ratio)
	}
}

// TestValidate covers themes gpsu refuses. That covers the name, the kind,
// the palette, the overrides, and the credit.
func TestValidate(t *testing.T) {
	t.Parallel()

	valid := validTheme()
	require.NoError(t, valid.Validate())

	noCredit := validTheme()
	noCredit.Credit = nil
	require.NoError(t, noCredit.Validate())

	for name, change := range map[string]func(*Theme){
		"empty name":        func(th *Theme) { th.Name = "" },
		"spaced name":       func(th *Theme) { th.Name = " Night" },
		"long name":         func(th *Theme) { th.Name = strings.Repeat("n", MaxName+1) },
		"control name":      func(th *Theme) { th.Name = "Night\n" },
		"kind":              func(th *Theme) { th.Kind = "dim" },
		"unknown role":      func(th *Theme) { th.Palette["sidebar"] = white },
		"missing role":      func(th *Theme) { delete(th.Palette, RoleAccent) },
		"unknown token":     func(th *Theme) { th.Overrides = Colors{"glow": white} },
		"long credit":       func(th *Theme) { th.Credit.Author = strings.Repeat("a", maxCredit+1) },
		"control credit":    func(th *Theme) { th.Credit.License = "MIT\x00" },
		"insecure link":     func(th *Theme) { th.Credit.URL = "http://example.com" },
		"script link":       func(th *Theme) { th.Credit.URL = "javascript:alert(1)" },
		"link without host": func(th *Theme) { th.Credit.URL = "https:///path" },
	} {
		theme := validTheme()
		change(&theme)
		require.ErrorIs(t, theme.Validate(), ErrInvalid, name)
	}
}
