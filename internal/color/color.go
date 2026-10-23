// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package color

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// RGB is an sRGB color with 8 bits per channel.
type RGB struct {
	// R is the red channel.
	R uint8

	// G is the green channel.
	G uint8

	// B is the blue channel.
	B uint8
}

// Hex digit counts a color may have.
const (
	// shortDigits is "#RGB".
	shortDigits = 3

	// shortAlphaDigits is "#RGBA".
	shortAlphaDigits = 4

	// longDigits is "#RRGGBB".
	longDigits = 6

	// longAlphaDigits is "#RRGGBBAA".
	longAlphaDigits = 8
)

// Channel limits.
const (
	// maxChannel is the largest 8-bit channel value.
	maxChannel = 255

	// hexBase is the base of hex digits.
	hexBase = 16

	// channelBits is the width of a channel.
	channelBits = 8

	// digitBits is the width of a hex digit.
	digitBits = 4

	// redShift moves red's bits of "RRGGBB" to the bottom.
	redShift = 2 * channelBits
)

// WCAG 2.2 relative luminance and contrast ratio.
const (
	// redWeight is red's share of luminance.
	redWeight = 0.2126

	// greenWeight is green's share of luminance.
	greenWeight = 0.7152

	// blueWeight is blue's share of luminance.
	blueWeight = 0.0722

	// flare is added to both luminances of a contrast ratio.
	flare = 0.05
)

// The sRGB transfer function of CSS Color Module Level 4 §10.2.
const (
	// linearBelow is the encoded value below which the curve is linear.
	linearBelow = 0.04045

	// linearSlope divides encoded values on the linear part.
	linearSlope = 12.92

	// gammaOffset is added to encoded values on the curved part.
	gammaOffset = 0.055

	// gammaScale divides encoded values on the curved part.
	gammaScale = 1.055

	// gamma is the curved part's exponent.
	gamma = 2.4

	// encodedBelow is the linear value below which encoding is linear.
	encodedBelow = 0.0031308
)

// ErrHex reports a string that is not a hex color.
var ErrHex = errors.New("color: not a hex color")

// ParseHex reads a hex color such as "#0E7490" or "#FFF". The "#" is
// optional. Case does not matter.
//
// Parameters:
//   - text: the color.
//
// Returns:
//   - RGB: the color.
//   - error: [ErrHex] for anything else, including a color with alpha.
func ParseHex(text string) (RGB, error) {
	parsed, alpha, err := ParseAlpha(text)
	if err != nil {
		return RGB{}, err
	}

	digits := len(strings.TrimPrefix(strings.TrimSpace(text), "#"))
	if alpha != 1 || digits == shortAlphaDigits || digits == longAlphaDigits {
		return RGB{}, fmt.Errorf("%w: %q has alpha", ErrHex, text)
	}

	return parsed, nil
}

// ParseAlpha reads a hex color that may carry alpha, such as "#0E749080".
//
// Parameters:
//   - text: the color, with 3, 4, 6, or 8 hex digits.
//
// Returns:
//   - RGB: the color.
//   - float64: its alpha from 0 to 1. It is 1 without an alpha digit.
//   - error: [ErrHex] for anything else.
func ParseAlpha(text string) (RGB, float64, error) {
	digits := strings.TrimPrefix(strings.TrimSpace(text), "#")

	switch len(digits) {
	case shortDigits, shortAlphaDigits:
		var long strings.Builder

		for _, digit := range digits {
			long.WriteRune(digit)
			long.WriteRune(digit)
		}

		digits = long.String()
	case longDigits, longAlphaDigits:
	default:
		return RGB{}, 0, fmt.Errorf("%w: %q", ErrHex, text)
	}

	value, err := strconv.ParseUint(digits, hexBase, len(digits)*digitBits)
	if err != nil {
		return RGB{}, 0, fmt.Errorf("%w: %q", ErrHex, text)
	}

	alpha := 1.0

	if len(digits) == longAlphaDigits {
		alpha = float64(value&maxChannel) / maxChannel

		value >>= channelBits
	}

	return RGB{
		R: uint8(value >> redShift),    //nolint:gosec // The shift leaves 8 bits.
		G: uint8(value >> channelBits), //nolint:gosec // The conversion keeps the low 8 bits on purpose.
		B: uint8(value),                //nolint:gosec // The conversion keeps the low 8 bits on purpose.
	}, alpha, nil
}

// FromUnit returns the color with channels from 0 to 1. It clamps each
// channel to that range and rounds it to 8 bits.
//
// Parameters:
//   - r: red.
//   - g: green.
//   - b: blue.
//
// Returns:
//   - RGB: the color.
func FromUnit(r, g, b float64) RGB {
	return RGB{R: toByte(r), G: toByte(g), B: toByte(b)}
}

// Over returns a color with alpha drawn over an opaque background. It blends
// the sRGB values as browsers do.
//
// Parameters:
//   - c: the color.
//   - alpha: its alpha from 0 to 1.
//   - background: the background.
//
// Returns:
//   - RGB: the color seen.
func Over(c RGB, alpha float64, background RGB) RGB {
	blend := func(top, bottom uint8) float64 {
		return (alpha*float64(top) + (1-alpha)*float64(bottom)) / maxChannel
	}

	return FromUnit(blend(c.R, background.R), blend(c.G, background.G), blend(c.B, background.B))
}

// Contrast returns the WCAG 2.2 contrast ratio of two colors. It is the
// lighter color's relative luminance plus 0.05 over the darker one's plus
// 0.05. It ranges from 1 to 21.
//
// Parameters:
//   - a: one color.
//   - b: the other.
//
// Returns:
//   - float64: the ratio.
func Contrast(a, b RGB) float64 {
	lighter, darker := a.Luminance(), b.Luminance()
	if darker > lighter {
		lighter, darker = darker, lighter
	}

	return (lighter + flare) / (darker + flare)
}

// Hex returns the color as "#RRGGBB" in upper case.
//
// Returns:
//   - string: the color.
func (c RGB) Hex() string {
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

// Luminance returns the color's relative luminance as WCAG 2.2 defines it.
//
// Returns:
//   - float64: the luminance from 0 for black to 1 for white.
func (c RGB) Luminance() float64 {
	r, g, b := c.linear()

	return redWeight*r + greenWeight*g + blueWeight*b
}

// MarshalText writes the color as "#RRGGBB".
//
// Returns:
//   - []byte: the color.
//   - error: always nil.
func (c RGB) MarshalText() ([]byte, error) {
	return []byte(c.Hex()), nil
}

// String returns the color as "#RRGGBB".
//
// Returns:
//   - string: the color.
func (c RGB) String() string {
	return c.Hex()
}

// UnmarshalText reads a hex color without alpha.
//
// Parameters:
//   - text: the color.
//
// Returns:
//   - error: [ErrHex] for anything else.
func (c *RGB) UnmarshalText(text []byte) error {
	parsed, err := ParseHex(string(text))
	if err != nil {
		return err
	}

	*c = parsed

	return nil
}

// linear returns the color's channels as linear light from 0 to 1.
//
// Returns:
//   - r: red.
//   - g: green.
//   - b: blue.
func (c RGB) linear() (r, g, b float64) { //nolint:nonamedreturns // Same-type returns need names.
	return toLinear(c.R), toLinear(c.G), toLinear(c.B)
}

// toByte rounds a channel from 0 to 1 to 8 bits. It clamps values outside
// that range.
//
// Parameters:
//   - v: the channel.
//
// Returns:
//   - uint8: the channel.
func toByte(v float64) uint8 {
	if math.IsNaN(v) {
		return 0
	}

	return uint8(math.Round(min(max(v, 0), 1) * maxChannel))
}

// toLinear converts an 8-bit sRGB channel to linear light. It uses the
// transfer function of WCAG 2.2 and CSS Color Module Level 4 §10.2.
//
// Parameters:
//   - channel: the channel.
//
// Returns:
//   - float64: linear light from 0 to 1.
func toLinear(channel uint8) float64 {
	return decode(float64(channel) / maxChannel)
}

// decode converts an encoded channel from 0 to 1 to linear light. sRGB and
// Display P3 share the curve.
//
// Parameters:
//   - v: the encoded channel.
//
// Returns:
//   - float64: linear light.
func decode(v float64) float64 {
	if v <= linearBelow {
		return v / linearSlope
	}

	return math.Pow((v+gammaOffset)/gammaScale, gamma)
}

// toEncoded converts linear light to an sRGB channel from 0 to 1. It is the
// inverse of [toLinear].
//
// Parameters:
//   - v: linear light.
//
// Returns:
//   - float64: the encoded channel.
func toEncoded(v float64) float64 {
	if math.Abs(v) <= encodedBelow {
		return v * linearSlope
	}

	return math.Copysign(gammaScale*math.Pow(math.Abs(v), 1/gamma)-gammaOffset, v)
}
