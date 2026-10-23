// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"math"

	"github.com/nicholas-fedor/gpsu/internal/color"
)

// statusTokens are the tokens one status role drives.
type statusTokens struct {
	// role is the palette role.
	role Role

	// main is the status color.
	main Token

	// soft is its notice background.
	soft Token

	// text is its notice text, or "" when it has none.
	text Token
}

// seriesToken pairs a chart role with its token.
type seriesToken struct {
	// role is the palette role.
	role Role

	// token is the token.
	token Token
}

// Shares of one color mixed into another in OKLab.
const (
	// pageShare darkens a dark theme's surface into its page.
	pageShare = 0.3

	// lightPageShare tints a light theme's surface toward its text for the
	// page.
	lightPageShare = 0.04

	// mutedShare tints a surface toward text for a quiet area.
	mutedShare = 0.06

	// borderShare tints a surface toward text for a border.
	borderShare = 0.13

	// strongBorderShare tints a surface toward text for an input's border.
	strongBorderShare = 0.35

	// textMutedShare fades text toward the surface for secondary text.
	textMutedShare = 0.3

	// textSubtleShare fades text toward the surface for the quietest text.
	textSubtleShare = 0.45

	// noticeShare tints a surface toward a notice tone.
	noticeShare = 0.75

	// navActiveShare tints the navigation toward its ink for the current
	// link.
	navActiveShare = 0.1

	// navTextShare tints the navigation toward its ink for a link.
	navTextShare = 0.78

	// navMutedShare tints the navigation toward its ink for a heading.
	navMutedShare = 0.55
)

// OKLab lightness used in derivation.
const (
	// hoverStep is how far a hovered button moves from the accent.
	hoverStep = 0.07

	// inkLightness is a dark label on a bright button.
	inkLightness = 0.15

	// darkStatusText is a dark theme's status text.
	darkStatusText = 0.88

	// lightStatusText is a light theme's status text.
	lightStatusText = 0.35

	// lightNotice is a light theme's notice tone.
	lightNotice = 0.95

	// darkNoticeStep is how far a dark theme's notice tone sits above its
	// surface.
	darkNoticeStep = 0.06

	// darkNavBelow is the luminance under which the navigation counts as
	// dark.
	darkNavBelow = 0.18
)

// Fixed colors.
var (
	// white is white.
	white = color.RGB{R: math.MaxUint8, G: math.MaxUint8, B: math.MaxUint8}

	// black is black.
	black = color.RGB{R: 0, G: 0, B: 0}
)

// statuses lists the status roles.
var statuses = []statusTokens{
	{role: RoleOK, main: OK, soft: OKSoft, text: ""},
	{role: RoleWarn, main: Warn, soft: WarnSoft, text: WarnText},
	{role: RoleCritical, main: Critical, soft: CriticalSoft, text: CriticalText},
	{role: RoleInfo, main: Info, soft: InfoSoft, text: InfoText},
}

// series lists each chart role with its token.
var series = []seriesToken{
	{role: RoleCPU1, token: SeriesCPU1},
	{role: RoleCPU2, token: SeriesCPU2},
	{role: RoleInlet, token: SeriesInlet},
	{role: RoleExhaust, token: SeriesExhaust},
	{role: RoleFan, token: SeriesFan},
	{role: RolePower, token: SeriesPower},
}

// derive returns every token for a palette. A role the palette lacks takes
// the color gpsu's own theme of the same kind uses. Nothing here checks
// contrast. [fix] does that after.
//
// Parameters:
//   - kind: light or dark.
//   - palette: the palette.
//
// Returns:
//   - Colors: a color for every token.
func derive(kind Kind, palette Palette) Colors {
	fallback := gpsuColors(kind)
	pick := func(role Role, otherwise color.RGB) color.RGB {
		if c, found := palette[role]; found {
			return c
		}

		return otherwise
	}

	surface, text, accent := pick(RoleSurface, fallback[Surface]), pick(RoleText, fallback[Text]),
		pick(RoleAccent, fallback[Accent])

	colors := make(Colors, len(tokens))

	colors[Surface], colors[Text], colors[Accent] = surface, text, accent
	deriveBase(colors, kind, pick)
	deriveAccent(colors, kind)
	deriveStatus(colors, kind, pick, fallback)
	deriveNav(colors, kind, pick)

	for _, line := range series {
		colors[line.token] = pick(line.role, fallback[line.token])
	}

	return colors
}

// deriveBase sets the page, the quiet areas, the borders, and the text.
//
// Parameters:
//   - colors: the colors so far. It holds the surface and the text.
//   - kind: light or dark.
//   - pick: returns a palette role or a fallback.
func deriveBase(colors Colors, kind Kind, pick func(Role, color.RGB) color.RGB) {
	surface, text := colors[Surface], colors[Text]

	page := color.Mix(surface, text, lightPageShare)
	if kind == Dark {
		page = color.Mix(surface, black, pageShare)
	}

	colors[Background] = pick(RoleBackground, page)
	colors[SurfaceMuted] = color.Mix(surface, text, mutedShare)
	colors[Border] = color.Mix(surface, text, borderShare)
	colors[BorderStrong] = color.Mix(surface, text, strongBorderShare)
	colors[TextMuted] = color.Mix(text, surface, textMutedShare)
	colors[TextSubtle] = color.Mix(text, surface, textSubtleShare)
}

// deriveAccent sets the hovered button, the soft accent, the button's label,
// and the switch's knob. The hovered button moves away from the label in
// lightness. The label therefore stays readable on both.
//
// Parameters:
//   - colors: the colors so far. It holds the base colors.
//   - kind: light or dark.
func deriveAccent(colors Colors, kind Kind) {
	accent := colors[Accent]
	label := clearest([]color.RGB{white, accent.WithLightness(inkLightness)}, accent)

	step := hoverStep
	if label.Lightness() > accent.Lightness() {
		step = -hoverStep
	}

	colors[AccentHover] = accent.WithLightness(accent.Lightness() + step)
	colors[AccentSoft] = notice(colors[Surface], accent, kind)
	colors[OnAccent] = label
	colors[Knob] = clearest([]color.RGB{white, colors[Background]}, accent, colors[BorderStrong])
}

// deriveStatus sets each status with its notice colors.
//
// Parameters:
//   - colors: the colors so far. It holds the base colors.
//   - kind: light or dark.
//   - pick: returns a palette role or a fallback.
//   - fallback: gpsu's own colors of the kind.
func deriveStatus(colors Colors, kind Kind, pick func(Role, color.RGB) color.RGB, fallback Colors) {
	textLightness := lightStatusText
	if kind == Dark {
		textLightness = darkStatusText
	}

	for _, status := range statuses {
		main := pick(status.role, fallback[status.main])

		colors[status.main] = main
		colors[status.soft] = notice(colors[Surface], main, kind)

		if status.text != "" {
			colors[status.text] = main.WithLightness(textLightness)
		}
	}

	critical := colors[Critical]

	colors[OnCritical] = clearest([]color.RGB{white, critical.WithLightness(inkLightness)}, critical)
}

// deriveNav sets the navigation. A dark navigation takes white ink. A light
// one takes the theme's text.
//
// Parameters:
//   - colors: the colors so far. It holds the base colors.
//   - kind: light or dark.
//   - pick: returns a palette role or a fallback.
func deriveNav(colors Colors, kind Kind, pick func(Role, color.RGB) color.RGB) {
	nav := color.Mix(colors[Surface], colors[Text], mutedShare)
	if kind == Dark {
		nav = color.Mix(colors[Background], black, pageShare)
	}

	nav = pick(RoleNav, nav)

	ink := white
	if nav.Luminance() >= darkNavBelow {
		ink = colors[Text]
	}

	colors[NavBackground] = nav
	colors[NavActive] = color.Mix(nav, ink, navActiveShare)
	colors[NavText] = color.Mix(nav, ink, navTextShare)
	colors[NavTextStrong] = ink
	colors[NavTextMuted] = color.Mix(nav, ink, navMutedShare)
}

// notice returns the background of a notice in a color. It keeps the
// color's hue at a lightness near the surface.
//
// Parameters:
//   - surface: the card the notice sits in.
//   - tint: the color.
//   - kind: light or dark.
//
// Returns:
//   - color.RGB: the background.
func notice(surface, tint color.RGB, kind Kind) color.RGB {
	tone := lightNotice
	if kind == Dark {
		tone = surface.Lightness() + darkNoticeStep
	}

	return color.Mix(surface, tint.WithLightness(tone), noticeShare)
}

// clearest returns the candidate with the best worst contrast against the
// backgrounds.
//
// Parameters:
//   - candidates: the colors to choose from. It is not empty.
//   - backgrounds: the colors the choice sits on.
//
// Returns:
//   - color.RGB: the candidate.
func clearest(candidates []color.RGB, backgrounds ...color.RGB) color.RGB {
	best, bestRatio := candidates[0], 0.0

	for _, candidate := range candidates {
		worst := maxRatio

		for _, background := range backgrounds {
			worst = min(worst, color.Contrast(candidate, background))
		}

		if worst > bestRatio {
			best, bestRatio = candidate, worst
		}
	}

	return best
}
