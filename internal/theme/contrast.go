// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import "github.com/nicholas-fedor/gpsu/internal/color"

// Check is a contrast a theme must reach. A foreground must stand out
// against each of its backgrounds.
type Check struct {
	// Foreground is the token drawn on top.
	Foreground Token

	// Backgrounds are the tokens it is drawn on.
	Backgrounds []Token

	// Ratio is the WCAG 2.2 contrast ratio it needs.
	Ratio float64
}

// Result is how a theme fares on one check.
type Result struct {
	// Against is the background with the lowest ratio.
	Against Token

	// Check is the check.
	Check Check

	// Ratio is the lowest ratio against any background.
	Ratio float64

	// Overridden reports that an admin set the foreground. gpsu checks it but
	// never changes it.
	Overridden bool
}

// Adjustment is a color gpsu changed to reach a check.
type Adjustment struct {
	// Token is the token.
	Token Token

	// From is the color before.
	From color.RGB

	// To is the color after.
	To color.RGB
}

// WCAG 2.2 contrast ratios.
const (
	// TextRatio is what text needs (SC 1.4.3, Level AA).
	TextRatio = 4.5

	// GraphicRatio is what borders, icons, and chart lines need (SC 1.4.11,
	// Level AA).
	GraphicRatio = 3

	// maxRatio is the highest ratio there is.
	maxRatio = 21.0
)

// checks lists every check. A check runs after the checks that fix its
// backgrounds. A palette's accent and status colors fill buttons, dots,
// borders, and chart lines. They need the graphic ratio. Text in those
// colors uses their text tokens. Those need the text ratio.
var checks = []Check{
	{Foreground: Text, Backgrounds: []Token{Background, Surface, SurfaceMuted}, Ratio: TextRatio},
	{Foreground: TextMuted, Backgrounds: []Token{Background, Surface, SurfaceMuted}, Ratio: TextRatio},
	{Foreground: TextSubtle, Backgrounds: []Token{Background, Surface, SurfaceMuted}, Ratio: TextRatio},
	{Foreground: BorderStrong, Backgrounds: []Token{Background, Surface}, Ratio: GraphicRatio},
	{Foreground: Accent, Backgrounds: []Token{Background, Surface}, Ratio: GraphicRatio},
	{Foreground: AccentText, Backgrounds: []Token{Background, Surface, AccentSoft}, Ratio: TextRatio},
	{Foreground: OnAccent, Backgrounds: []Token{Accent}, Ratio: TextRatio},
	{Foreground: AccentHover, Backgrounds: []Token{OnAccent}, Ratio: TextRatio},
	{Foreground: Knob, Backgrounds: []Token{Accent, BorderStrong}, Ratio: GraphicRatio},
	{Foreground: OK, Backgrounds: []Token{Surface}, Ratio: GraphicRatio},
	{Foreground: OKText, Backgrounds: []Token{Surface, OKSoft}, Ratio: TextRatio},
	{Foreground: Warn, Backgrounds: []Token{Surface}, Ratio: GraphicRatio},
	{Foreground: WarnText, Backgrounds: []Token{Surface, WarnSoft}, Ratio: TextRatio},
	{Foreground: Critical, Backgrounds: []Token{Surface}, Ratio: GraphicRatio},
	{Foreground: CriticalText, Backgrounds: []Token{Surface, CriticalSoft}, Ratio: TextRatio},
	{Foreground: OnCritical, Backgrounds: []Token{Critical}, Ratio: TextRatio},
	{Foreground: Info, Backgrounds: []Token{Surface}, Ratio: GraphicRatio},
	{Foreground: InfoText, Backgrounds: []Token{Surface, InfoSoft}, Ratio: TextRatio},
	{Foreground: NavText, Backgrounds: []Token{NavBackground, NavActive}, Ratio: TextRatio},
	{Foreground: NavTextStrong, Backgrounds: []Token{NavBackground, NavActive}, Ratio: TextRatio},
	{Foreground: NavTextMuted, Backgrounds: []Token{NavBackground, NavActive}, Ratio: TextRatio},
	{Foreground: SeriesCPU1, Backgrounds: []Token{Surface}, Ratio: GraphicRatio},
	{Foreground: SeriesCPU2, Backgrounds: []Token{Surface}, Ratio: GraphicRatio},
	{Foreground: SeriesInlet, Backgrounds: []Token{Surface}, Ratio: GraphicRatio},
	{Foreground: SeriesExhaust, Backgrounds: []Token{Surface}, Ratio: GraphicRatio},
	{Foreground: SeriesFan, Backgrounds: []Token{Surface}, Ratio: GraphicRatio},
	{Foreground: SeriesPower, Backgrounds: []Token{Surface}, Ratio: GraphicRatio},
}

// Checks returns every check in the order gpsu runs them.
//
// Returns:
//   - []Check: the checks. The caller may change the slice but not the
//     checks in it.
func Checks() []Check {
	return append([]Check(nil), checks...)
}

// Passes reports whether the result reaches its check's ratio.
//
// Returns:
//   - bool: true when it does.
func (r *Result) Passes() bool {
	return r.Ratio >= r.Check.Ratio
}

// fix raises each foreground that falls short of its check. It changes only
// the foreground's lightness. It leaves an overridden foreground alone.
//
// Parameters:
//   - colors: the colors. fix changes them in place.
//   - overridden: the tokens an admin set.
func fix(colors, overridden Colors) {
	for _, check := range checks {
		if _, set := overridden[check.Foreground]; set {
			continue
		}

		backgrounds := make([]color.RGB, 0, len(check.Backgrounds))
		for _, background := range check.Backgrounds {
			backgrounds = append(backgrounds, colors[background])
		}

		colors[check.Foreground] = color.Reach(colors[check.Foreground], backgrounds, check.Ratio)
	}
}

// evaluate measures every check.
//
// Parameters:
//   - colors: the colors.
//   - overridden: the tokens an admin set.
//
// Returns:
//   - []Result: a result for each check, in check order.
func evaluate(colors, overridden Colors) []Result {
	results := make([]Result, 0, len(checks))

	for _, check := range checks {
		result := Result{Against: "", Check: check, Ratio: maxRatio, Overridden: false}

		_, result.Overridden = overridden[check.Foreground]

		for _, background := range check.Backgrounds {
			ratio := color.Contrast(colors[check.Foreground], colors[background])
			if ratio < result.Ratio {
				result.Ratio, result.Against = ratio, background
			}
		}

		results = append(results, result)
	}

	return results
}
