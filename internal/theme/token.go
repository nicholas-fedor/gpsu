// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"slices"

	"github.com/nicholas-fedor/gpsu/internal/color"
)

// Token is one color the web UI uses. The stylesheet names it --gpsu-<token>.
type Token string

// Colors holds a color for each token.
type Colors map[Token]color.RGB

// Tokens. The page and its cards.
const (
	// Background is the page behind the cards.
	Background Token = "bg"

	// Surface is a card.
	Surface Token = "surface" //nolint:goconst // A token shares its name with the palette role that sets it.

	// SurfaceMuted is a quiet area inside a card such as a table header.
	SurfaceMuted Token = "surface-muted"

	// Border is a card's or a divider's border.
	Border Token = "border"

	// BorderStrong is an input's border and a switch that is off.
	BorderStrong Token = "border-strong"

	// Text is body text.
	Text Token = "text" //nolint:goconst // A token shares its name with the palette role that sets it.

	// TextMuted is secondary text.
	TextMuted Token = "text-muted"

	// TextSubtle is the quietest text such as a timestamp.
	TextSubtle Token = "text-subtle"
)

// Tokens. The accent.
const (
	// Accent is a primary button, the focus ring, and a selected control.
	Accent Token = "accent" //nolint:goconst // A token shares its name with the palette role that sets it.

	// AccentText is a link and other text in the accent.
	AccentText Token = "accent-text"

	// AccentHover is a primary button under the pointer.
	AccentHover Token = "accent-hover"

	// AccentSoft is a selected or highlighted area.
	AccentSoft Token = "accent-soft"

	// OnAccent is a primary button's label.
	OnAccent Token = "on-accent"

	// Knob is a switch's knob.
	Knob Token = "knob"
)

// Tokens. Status.
const (
	// OK is a healthy state.
	OK Token = "ok"

	// OKSoft is the background of a healthy notice.
	OKSoft Token = "ok-soft"

	// OKText is a healthy notice's text.
	OKText Token = "ok-text"

	// Warn is a state that needs attention.
	Warn Token = "warn" //nolint:goconst // A token shares its name with the palette role that sets it.

	// WarnSoft is the background of a warning.
	WarnSoft Token = "warn-soft"

	// WarnText is a warning's text and other text in the warning color.
	WarnText Token = "warn-text"

	// Critical is a failure and a destructive action.
	Critical Token = "critical" //nolint:goconst // A token shares its name with the palette role that sets it.

	// CriticalSoft is the background of an error.
	CriticalSoft Token = "critical-soft"

	// CriticalText is an error's text and a destructive action's label.
	CriticalText Token = "critical-text"

	// OnCritical is a destructive button's label.
	OnCritical Token = "on-critical"

	// Info is a neutral notice.
	Info Token = "info" //nolint:goconst // A token shares its name with the palette role that sets it.

	// InfoSoft is the background of a notice.
	InfoSoft Token = "info-soft"

	// InfoText is a notice's text.
	InfoText Token = "info-text"
)

// Tokens. The navigation.
const (
	// NavBackground is the navigation's background.
	NavBackground Token = "nav-bg"

	// NavText is a navigation link.
	NavText Token = "nav-text"

	// NavActive is the current page's link and the account card.
	NavActive Token = "nav-active"

	// NavTextStrong is the logo, the current link, and the user's name.
	NavTextStrong Token = "nav-text-strong"

	// NavTextMuted is a heading or a status in the navigation.
	NavTextMuted Token = "nav-text-muted"
)

// Tokens. Chart series.
const (
	// SeriesCPU1 is the first CPU's temperature.
	SeriesCPU1 Token = "series-cpu1"

	// SeriesCPU2 is the second CPU's temperature.
	SeriesCPU2 Token = "series-cpu2"

	// SeriesInlet is the inlet temperature.
	SeriesInlet Token = "series-inlet"

	// SeriesExhaust is the exhaust temperature.
	SeriesExhaust Token = "series-exhaust"

	// SeriesFan is fan speed.
	SeriesFan Token = "series-fan"

	// SeriesPower is power draw.
	SeriesPower Token = "series-power"
)

// tokens lists every token in the stylesheet's order.
var tokens = []Token{
	Background, Surface, SurfaceMuted, Border, BorderStrong, Text, TextMuted, TextSubtle,
	Accent, AccentText, AccentHover, AccentSoft, OnAccent, Knob,
	OK, OKSoft, OKText, Warn, WarnSoft, WarnText,
	Critical, CriticalSoft, CriticalText, OnCritical, Info, InfoSoft, InfoText,
	NavBackground, NavText, NavActive, NavTextStrong, NavTextMuted,
	SeriesCPU1, SeriesCPU2, SeriesInlet, SeriesExhaust, SeriesFan, SeriesPower,
}

// AllTokens returns every token in the stylesheet's order.
//
// Returns:
//   - []Token: the tokens. The caller may change the slice.
func AllTokens() []Token {
	return append([]Token(nil), tokens...)
}

// Known reports whether gpsu uses the token.
//
// Returns:
//   - bool: true for a token in [AllTokens].
func (t Token) Known() bool {
	return slices.Contains(tokens, t)
}
