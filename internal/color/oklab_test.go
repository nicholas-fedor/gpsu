// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package color

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestLab covers conversion to OKLab. White and black sit at the ends of
// lightness. Red matches CSS Color Module Level 4's oklab(62.8% 0.2249
// 0.1258). Every gray converts and back unchanged.
func TestLab(t *testing.T) {
	t.Parallel()

	assert.InDelta(t, 1.0, RGB{R: 255, G: 255, B: 255}.Lightness(), 1e-9)
	assert.InDelta(t, 0.0, RGB{}.Lightness(), 1e-9)

	red := toLab(RGB{R: 255, G: 0, B: 0})
	assert.InDelta(t, 0.628, red.l, 0.001)
	assert.InDelta(t, 0.2249, red.a, 0.001)
	assert.InDelta(t, 0.1258, red.b, 0.001)

	for level := range 256 {
		gray := RGB{R: uint8(level), G: uint8(level), B: uint8(level)}
		assert.Equal(t, gray, toLab(gray).rgb(), "%+v", level)
	}
}

// TestMix covers mixing in OKLab. Half black and half white is the CSS
// color-mix() result. The ends return each color. Shares outside 0 to 1
// clamp.
func TestMix(t *testing.T) {
	t.Parallel()

	white, black := RGB{R: 255, G: 255, B: 255}, RGB{}
	assert.Equal(t, RGB{R: 0x63, G: 0x63, B: 0x63}, Mix(black, white, 0.5))

	accent := mustHex(t, "#0E7490")
	assert.Equal(t, accent, Mix(accent, white, 0))
	assert.Equal(t, white, Mix(accent, white, 1))
	assert.Equal(t, white, Mix(accent, white, 2))
}

// TestWithLightness covers changing lightness at the same hue. A light red
// stays red and fits the gamut. Lightness past either end gives white or
// black. The same lightness gives the color back.
func TestWithLightness(t *testing.T) {
	t.Parallel()

	red := RGB{R: 255, G: 0, B: 0}
	assert.Equal(t, red, red.WithLightness(red.Lightness()))
	assert.Equal(t, RGB{R: 255, G: 255, B: 255}, red.WithLightness(1.2))
	assert.Equal(t, RGB{}, red.WithLightness(-0.1))

	light := red.WithLightness(0.9)
	assert.InDelta(t, 0.9, light.Lightness(), 0.005)
	assert.Greater(t, light.R, light.G, "it stays red")
	assert.Greater(t, light.R, light.B, "it stays red")
}

// TestReach covers fixing contrast. A color that passes is kept. The default
// themes' failing subtle text moves only as far as it must. A label that no
// lighter color can save turns dark. A ratio nothing reaches gives the best
// color found.
func TestReach(t *testing.T) {
	t.Parallel()

	surfaces := []RGB{mustHex(t, "#121826"), mustHex(t, "#0B0F17"), mustHex(t, "#1A2232")}

	text := mustHex(t, "#E6EAF0")
	assert.Equal(t, text, Reach(text, surfaces, 4.5))

	subtle := Reach(mustHex(t, "#6E7A8D"), surfaces, 4.5)
	for _, surface := range surfaces {
		assert.GreaterOrEqual(t, Contrast(subtle, surface), 4.5)
	}

	assert.Less(t, subtle.Lightness()-mustHex(t, "#6E7A8D").Lightness(), 0.06, "it moves only as far as it must")

	label := Reach(RGB{R: 255, G: 255, B: 255}, []RGB{mustHex(t, "#F87171")}, 4.5)
	assert.GreaterOrEqual(t, Contrast(label, mustHex(t, "#F87171")), 4.5)
	assert.Less(t, label.Lightness(), 0.5, "it turns dark")

	gray := mustHex(t, "#777777")
	best := Reach(gray, []RGB{{}, {R: 255, G: 255, B: 255}}, 21)
	assert.Less(t, Contrast(best, RGB{}), 21.0)
	assert.GreaterOrEqual(t, min(Contrast(best, RGB{}), Contrast(best, RGB{R: 255, G: 255, B: 255})),
		min(Contrast(gray, RGB{}), Contrast(gray, RGB{R: 255, G: 255, B: 255})))
}

// TestFromP3 covers Display P3 colors. White, black, and the grays are the
// same in both spaces. P3's full red lies outside sRGB and stays a strong
// red. A P3 color inside sRGB converts back to its sRGB value. The P3
// values of #996633 come from the matrices of CSS Color Module Level 4.
func TestFromP3(t *testing.T) {
	t.Parallel()

	assert.Equal(t, RGB{R: 255, G: 255, B: 255}, FromP3(1, 1, 1))
	assert.Equal(t, RGB{}, FromP3(0, 0, 0))
	assert.Equal(t, RGB{R: 0x80, G: 0x80, B: 0x80}, FromP3(128.0/255, 128.0/255, 128.0/255))

	red := FromP3(1, 0, 0)
	assert.Greater(t, int(red.R), int(red.G)+150)
	assert.Greater(t, int(red.R), int(red.B)+150)

	assert.Equal(t, RGB{R: 0x99, G: 0x66, B: 0x33}, FromP3(0.570855, 0.408678, 0.23534))
}
