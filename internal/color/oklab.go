// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package color

import "math"

// lab is a color in OKLab.
type lab struct {
	// l is the perceptual lightness from 0 to 1.
	l float64

	// a is the green to red axis.
	a float64

	// b is the blue to yellow axis.
	b float64
}

// matrix is a 3×3 matrix applied to a column of three values.
type matrix [3][3]float64

// Gamut mapping.
const (
	// gamutEpsilon is how far outside 0 to 1 a linear channel may fall and
	// still count as in gamut. Rounding to 8 bits absorbs it.
	gamutEpsilon = 0.00001

	// chromaPrecision is when the chroma search stops.
	chromaPrecision = 0.0001
)

// Contrast search.
const (
	// lightnessStep is how far apart in OKLab lightness [Reach] tries colors.
	lightnessStep = 0.005

	// lightnessSteps is how many steps reach from one end of lightness to
	// the other.
	lightnessSteps = 200
)

// The conversions of CSS Color Module Level 4 §19 (conversions.js).
var (
	// linearToXYZ converts linear sRGB to CIE XYZ relative to D65.
	linearToXYZ = matrix{
		{506752.0 / 1228815, 87881.0 / 245763, 12673.0 / 70218},
		{87098.0 / 409605, 175762.0 / 245763, 12673.0 / 175545},
		{7918.0 / 409605, 87881.0 / 737289, 1001167.0 / 1053270},
	}

	// p3ToXYZ converts linear Display P3 to CIE XYZ relative to D65.
	p3ToXYZ = matrix{
		{608311.0 / 1250200, 189793.0 / 714400, 198249.0 / 1000160},
		{35783.0 / 156275, 247089.0 / 357200, 198249.0 / 2500400},
		{0, 32229.0 / 714400, 5220557.0 / 5000800},
	}

	// xyzToLinear converts CIE XYZ relative to D65 to linear sRGB.
	xyzToLinear = matrix{
		{12831.0 / 3959, -329.0 / 214, -1974.0 / 3959},
		{-851781.0 / 878810, 1648619.0 / 878810, 36519.0 / 878810},
		{705.0 / 12673, -2585.0 / 12673, 705.0 / 667},
	}

	// xyzToLMS converts CIE XYZ to cone responses.
	xyzToLMS = matrix{
		{0.8190224379967030, 0.3619062600528904, -0.1288737815209879},
		{0.0329836539323885, 0.9292868615863434, 0.0361446663506424},
		{0.0481771893596242, 0.2642395317527308, 0.6335478284694309},
	}

	// lmsToOKLab converts cube roots of cone responses to OKLab.
	lmsToOKLab = matrix{
		{0.2104542683093140, 0.7936177747023054, -0.0040720430116193},
		{1.9779985324311684, -2.4285922420485799, 0.4505937096174110},
		{0.0259040424655478, 0.7827717124575296, -0.8086757549230774},
	}

	// lmsToXYZ converts cone responses to CIE XYZ.
	lmsToXYZ = matrix{
		{1.2268798758459243, -0.5578149944602171, 0.2813910456659647},
		{-0.0405757452148008, 1.1122868032803170, -0.0717110580655164},
		{-0.0763729366746601, -0.4214933324022432, 1.5869240198367816},
	}

	// okLabToLMS converts OKLab to cube roots of cone responses.
	okLabToLMS = matrix{
		{1, 0.3963377773761749, 0.2158037573099136},
		{1, -0.1055613458156586, -0.0638541728258133},
		{1, -0.0894841775298119, -1.2914855480194092},
	}
)

// FromP3 returns the sRGB color nearest a Display P3 color. A P3 color
// outside sRGB keeps its lightness and hue with less chroma.
//
// Parameters:
//   - r: red from 0 to 1.
//   - g: green from 0 to 1.
//   - b: blue from 0 to 1.
//
// Returns:
//   - RGB: the color.
func FromP3(r, g, b float64) RGB {
	x, y, z := p3ToXYZ.apply(decode(r), decode(g), decode(b))
	long, medium, short := xyzToLMS.apply(x, y, z)
	l, a, bb := lmsToOKLab.apply(math.Cbrt(long), math.Cbrt(medium), math.Cbrt(short))

	return lab{l: l, a: a, b: bb}.rgb()
}

// Mix returns a mix of two colors in OKLab. It mixes as CSS color-mix() does
// without an interpolation method (CSS Color Module Level 5 §3).
//
// Parameters:
//   - a: the first color.
//   - b: the second color.
//   - share: b's share from 0 for a alone to 1 for b alone.
//
// Returns:
//   - RGB: the mix.
func Mix(a, b RGB, share float64) RGB {
	from, to := toLab(a), toLab(b)

	share = min(max(share, 0), 1)

	return lab{
		l: from.l + (to.l-from.l)*share,
		a: from.a + (to.a-from.a)*share,
		b: from.b + (to.b-from.b)*share,
	}.rgb()
}

// Reach returns the color nearest foreground in OKLab lightness that has a
// contrast ratio of at least ratio against every background. It keeps the
// hue. It returns foreground when it already reaches the ratio. When no lightness reaches it,
// it returns the color with the best worst ratio.
//
// Parameters:
//   - foreground: the color.
//   - backgrounds: the colors it must stand out against.
//   - ratio: the WCAG 2.2 contrast ratio it needs.
//
// Returns:
//   - RGB: the color.
func Reach(foreground RGB, backgrounds []RGB, ratio float64) RGB {
	worst := func(candidate RGB) float64 {
		lowest := math.Inf(1)
		for _, background := range backgrounds {
			lowest = min(lowest, Contrast(candidate, background))
		}

		return lowest
	}

	best, bestRatio := foreground, worst(foreground)
	if bestRatio >= ratio {
		return foreground
	}

	start := foreground.Lightness()

	for step := 1; step <= lightnessSteps; step++ {
		for _, direction := range []float64{1, -1} {
			lightness := start + direction*float64(step)*lightnessStep
			if lightness < 0 || lightness > 1 {
				continue
			}

			candidate := foreground.WithLightness(lightness)

			reached := worst(candidate)
			if reached >= ratio {
				return candidate
			}

			if reached > bestRatio {
				best, bestRatio = candidate, reached
			}
		}
	}

	return best
}

// Lightness returns the color's OKLab lightness.
//
// Returns:
//   - float64: the lightness from 0 for black to 1 for white.
func (c RGB) Lightness() float64 {
	return toLab(c).l
}

// WithLightness returns the color with another OKLab lightness. It keeps the
// hue. It lowers the chroma only as far as the sRGB gamut needs. That is the
// constant-lightness, constant-hue chroma reduction of CSS Color Module
// Level 4 §14.2.
//
// Parameters:
//   - lightness: the lightness from 0 to 1.
//
// Returns:
//   - RGB: the color.
func (c RGB) WithLightness(lightness float64) RGB {
	from := toLab(c)

	return lab{l: lightness, a: from.a, b: from.b}.rgb()
}

// apply multiplies a column of three values by the matrix.
//
// Parameters:
//   - x: the first value.
//   - y: the second value.
//   - z: the third value.
//
// Returns:
//   - p: the first result.
//   - q: the second result.
//   - r: the third result.
func (m *matrix) apply(x, y, z float64) (p, q, r float64) { //nolint:nonamedreturns // Same-type returns need names.
	return m[0][0]*x + m[0][1]*y + m[0][2]*z,
		m[1][0]*x + m[1][1]*y + m[1][2]*z,
		m[2][0]*x + m[2][1]*y + m[2][2]*z
}

// linear converts the color to linear sRGB.
//
// Returns:
//   - red: red.
//   - green: green.
//   - blue: blue.
//   - inside: whether every channel is within the gamut.
func (c lab) linear() (red, green, blue float64, inside bool) { //nolint:nonamedreturns // Same-type returns need names.
	long, medium, short := okLabToLMS.apply(c.l, c.a, c.b)
	x, y, z := lmsToXYZ.apply(long*long*long, medium*medium*medium, short*short*short)

	red, green, blue = xyzToLinear.apply(x, y, z)

	fits := func(v float64) bool { return v >= -gamutEpsilon && v <= 1+gamutEpsilon }

	return red, green, blue, fits(red) && fits(green) && fits(blue)
}

// rgb converts the color to sRGB. A lightness of 1 or more is white. A
// lightness of 0 or less is black. Otherwise it lowers the chroma at the same
// hue until the color fits the gamut.
//
// Returns:
//   - RGB: the color.
func (c lab) rgb() RGB {
	switch {
	case c.l >= 1:
		return RGB{R: maxChannel, G: maxChannel, B: maxChannel}
	case c.l <= 0:
		return RGB{R: 0, G: 0, B: 0}
	default:
	}

	red, green, blue, inside := c.linear()
	if !inside {
		low, high := 0.0, 1.0

		for high-low > chromaPrecision {
			scale := (low + high) / 2 //nolint:mnd // The midpoint of a binary search.

			_, _, _, fits := lab{l: c.l, a: c.a * scale, b: c.b * scale}.linear()
			if fits {
				low = scale
			} else {
				high = scale
			}
		}

		red, green, blue, _ = lab{l: c.l, a: c.a * low, b: c.b * low}.linear()
	}

	return FromUnit(toEncoded(red), toEncoded(green), toEncoded(blue))
}

// toLab converts a color to OKLab.
//
// Parameters:
//   - c: the color.
//
// Returns:
//   - lab: the color in OKLab.
func toLab(c RGB) lab {
	x, y, z := linearToXYZ.apply(c.linear())
	long, medium, short := xyzToLMS.apply(x, y, z)
	l, a, b := lmsToOKLab.apply(math.Cbrt(long), math.Cbrt(medium), math.Cbrt(short))

	return lab{l: l, a: a, b: b}
}
