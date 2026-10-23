// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/color"
)

// TestDerive covers deriving tokens from a palette. Every token gets a
// color. The palette's own colors pass through. Missing roles take gpsu's
// colors of the same kind. A dark theme's page is darker than its cards.
// A light navigation takes the theme's text as its ink. A hovered button
// moves away from its label.
func TestDerive(t *testing.T) {
	t.Parallel()

	surface, text, accent := color.RGB{R: 0x28, G: 0x2A, B: 0x36}, color.RGB{R: 0xF8, G: 0xF8, B: 0xF2},
		color.RGB{R: 0xBD, G: 0x93, B: 0xF9}

	dark := derive(Dark, Palette{RoleSurface: surface, RoleText: text, RoleAccent: accent})
	for _, token := range tokens {
		assert.Contains(t, dark, token)
	}

	assert.Equal(t, surface, dark[Surface])
	assert.Equal(t, accent, dark[Accent])
	assert.Equal(t, gpsuColors(Dark)[SeriesPower], dark[SeriesPower])
	assert.Equal(t, gpsuColors(Dark)[Critical], dark[Critical])
	assert.Less(t, dark[Background].Lightness(), surface.Lightness())
	assert.Equal(t, white, dark[NavTextStrong])

	page := color.RGB{R: 0xEE, G: 0xEE, B: 0xEE}
	light := derive(Light, Palette{
		RoleSurface: white, RoleText: black, RoleAccent: accent, RoleBackground: page, RoleNav: page,
	})
	assert.Equal(t, page, light[Background])
	assert.Equal(t, page, light[NavBackground])
	assert.Equal(t, black, light[NavTextStrong], "a light navigation takes the text")
	assert.Greater(t, light[AccentHover].Lightness(), accent.Lightness(), "a dark label's hover is lighter")

	teal := color.RGB{R: 0x0E, G: 0x74, B: 0x90}
	labeled := derive(Light, Palette{RoleSurface: white, RoleText: black, RoleAccent: teal})
	assert.Equal(t, white, labeled[OnAccent])
	assert.Less(t, labeled[AccentHover].Lightness(), teal.Lightness(), "a white label's hover is darker")
}

// TestClearest covers choosing a label color. White wins on a dark button.
// Black wins on a light one.
func TestClearest(t *testing.T) {
	t.Parallel()

	candidates := []color.RGB{white, black}
	assert.Equal(t, white, clearest(candidates, color.RGB{R: 0x0E, G: 0x74, B: 0x90}))
	assert.Equal(t, black, clearest(candidates, color.RGB{R: 0xF8, G: 0x71, B: 0x71}))
}
