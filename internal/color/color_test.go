// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package color

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestParseHex covers the hex forms a theme may hold. Short and long forms
// read the same. Alpha and anything else are refused.
func TestParseHex(t *testing.T) {
	t.Parallel()

	for input, want := range map[string]RGB{
		"#0E7490":   {R: 0x0E, G: 0x74, B: 0x90},
		"0e7490":    {R: 0x0E, G: 0x74, B: 0x90},
		" #FFF ":    {R: 0xFF, G: 0xFF, B: 0xFF},
		"#a1b":      {R: 0xAA, G: 0x11, B: 0xBB},
		"#00000000": {},
	} {
		got, err := ParseHex(input)
		if input == "#00000000" {
			require.ErrorIs(t, err, ErrHex, "a color with alpha")

			continue
		}

		require.NoError(t, err, input)
		assert.Equal(t, want, got, input)
	}

	for _, input := range []string{"", "#", "#12", "#12345", "#GGGGGG", "#1234567", "#FFFF", "rgb(0,0,0)"} {
		_, err := ParseHex(input)
		require.ErrorIs(t, err, ErrHex, input)
	}
}

// TestParseAlpha covers colors with alpha. The alpha digit pair scales to 0
// to 1. A color without one is opaque.
func TestParseAlpha(t *testing.T) {
	t.Parallel()

	c, alpha, err := ParseAlpha("#0E749080")
	require.NoError(t, err)
	assert.Equal(t, RGB{R: 0x0E, G: 0x74, B: 0x90}, c)
	assert.InDelta(t, 128.0/255, alpha, 1e-9)

	c, alpha, err = ParseAlpha("#F008")
	require.NoError(t, err)
	assert.Equal(t, RGB{R: 0xFF, G: 0, B: 0}, c)
	assert.InDelta(t, 136.0/255, alpha, 1e-9)

	_, alpha, err = ParseAlpha("#123456")
	require.NoError(t, err)
	assert.InDelta(t, 1.0, alpha, 0)
}

// TestContrast covers WCAG 2.2 ratios. Black on white is 21:1. The order of
// the colors does not matter. The values match the default themes' audit.
func TestContrast(t *testing.T) {
	t.Parallel()

	white, black := RGB{R: 255, G: 255, B: 255}, RGB{}
	assert.InDelta(t, 21.0, Contrast(white, black), 1e-9)
	assert.InDelta(t, 21.0, Contrast(black, white), 1e-9)
	assert.InDelta(t, 1.0, Contrast(white, white), 1e-9)

	for _, test := range []struct {
		fg, bg string
		want   float64
	}{
		{fg: "#666E7B", bg: "#FFFFFF", want: 5.15},
		{fg: "#878E97", bg: "#F5F6F8", want: 3.06},
		{fg: "#FFFFFF", bg: "#F87171", want: 2.77},
		{fg: "#1F0A0A", bg: "#F87171", want: 6.86},
	} {
		assert.InDelta(t, test.want, Contrast(mustHex(t, test.fg), mustHex(t, test.bg)), 0.005, test.fg+" on "+test.bg)
	}
}

// TestFromUnitAndOver covers building colors from fractions. Values outside
// 0 to 1 clamp. NaN is black. Alpha blends over the background.
func TestFromUnitAndOver(t *testing.T) {
	t.Parallel()

	assert.Equal(t, RGB{R: 255, G: 0, B: 128}, FromUnit(1.5, -1, 0.5))
	assert.Equal(t, RGB{}, FromUnit(nanValue(), 0, 0))

	white, black := RGB{R: 255, G: 255, B: 255}, RGB{}
	assert.Equal(t, RGB{R: 128, G: 128, B: 128}, Over(white, 0.5, black))
	assert.Equal(t, white, Over(white, 1, black))
	assert.Equal(t, black, Over(white, 0, black))
}

// TestText covers colors in JSON. They write as upper case "#RRGGBB" and read
// back. Text that is not a color is refused.
func TestText(t *testing.T) {
	t.Parallel()

	c := RGB{R: 0x0E, G: 0x74, B: 0x90}
	assert.Equal(t, "#0E7490", c.String())

	data, err := json.Marshal(map[string]RGB{"accent": c})
	require.NoError(t, err)
	assert.JSONEq(t, `{"accent":"#0E7490"}`, string(data))

	var back map[string]RGB
	require.NoError(t, json.Unmarshal(data, &back))
	assert.Equal(t, c, back["accent"])

	require.ErrorIs(t, json.Unmarshal([]byte(`{"accent":"blue"}`), &back), ErrHex)
}

// TestTransfer covers the sRGB transfer function. Encoding a channel's
// linear light gives the channel back.
func TestTransfer(t *testing.T) {
	t.Parallel()

	for channel := range 256 {
		encoded := toEncoded(toLinear(uint8(channel)))
		assert.InDelta(t, float64(channel)/maxChannel, encoded, 1e-9, "%+v", channel)
	}
}

// mustHex parses a color a test names.
//
// Parameters:
//   - t: the test.
//   - s: the color.
//
// Returns:
//   - RGB: the color.
func mustHex(t *testing.T, s string) RGB {
	t.Helper()

	c, err := ParseHex(s)
	require.NoError(t, err)

	return c
}

// nanValue returns NaN without a constant expression the compiler rejects.
//
// Returns:
//   - float64: NaN.
func nanValue() float64 {
	zero := 0.0

	return zero / zero
}
