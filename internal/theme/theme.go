// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"errors"
	"maps"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// Kind is whether a theme is light or dark.
type Kind string

// Source is where a theme came from.
type Source string

// Credit names who made a theme and its license.
type Credit struct {
	// Author is who made it.
	Author string `json:"author"`

	// License is its license such as "MIT".
	License string `json:"license"`

	// Copyright is its copyright line.
	Copyright string `json:"copyright"`

	// URL is its home, or "".
	URL string `json:"url"`
}

// Theme is a palette with its overrides.
type Theme struct {
	// Palette is the theme's own colors.
	Palette Palette

	// Overrides are tokens an admin set by hand. gpsu checks them but never
	// changes them.
	Overrides Colors

	// Credit names who made the theme, or is nil.
	Credit *Credit

	// ID names the theme in links and preferences.
	ID string

	// Name is what people see.
	Name string

	// Kind is light or dark.
	Kind Kind

	// Source is where the theme came from.
	Source Source
}

// Resolved is a theme's colors after gpsu derives and checks them.
type Resolved struct {
	// Colors holds every token.
	Colors Colors

	// Kind is light or dark.
	Kind Kind

	// Adjusted lists the colors gpsu changed to reach contrast.
	Adjusted []Adjustment

	// Results holds every check.
	Results []Result
}

// Kinds.
const (
	// Light is a light theme.
	Light Kind = "light"

	// Dark is a dark theme.
	Dark Kind = "dark"
)

// Sources.
const (
	// Builtin is a theme gpsu ships. Nobody can change it.
	Builtin Source = "builtin"

	// Added is a theme an admin made in the web UI.
	Added Source = "added"

	// Imported is a theme an admin imported from a file.
	Imported Source = "imported"
)

// Limits.
const (
	// MaxName is the longest name in characters.
	MaxName = 64

	// maxCredit is the longest credit field in characters.
	maxCredit = 200

	// maxPasses is how many times [Theme.Resolve] derives and fixes at most.
	// A raised palette color settles within two.
	maxPasses = 4
)

// ErrInvalid reports a theme gpsu cannot use.
var ErrInvalid = errors.New("theme: invalid theme")

// Resolve derives every token and applies the overrides. It then raises the
// colors that fall short of contrast. A palette color gpsu raises feeds back
// into the palette. The colors derived from it then follow. A raised accent
// therefore gets a hover, a label, and a knob that suit it.
//
// Returns:
//   - Resolved: the colors with what gpsu changed and every check.
func (t *Theme) Resolve() Resolved {
	palette := make(Palette, len(t.Palette))
	maps.Copy(palette, t.Palette)

	first := t.colorsOf(palette)
	colors := first

	for range maxPasses {
		fixed := maps.Clone(colors)
		fix(fixed, t.Overrides)

		changed := false

		for _, role := range fixedRoles {
			token := roleToken(role)
			if fixed[token] != colors[token] {
				palette[role], changed = fixed[token], true
			}
		}

		colors = fixed

		if !changed {
			break
		}

		colors = t.colorsOf(palette)
	}

	return Resolved{
		Colors: colors, Adjusted: adjustments(first, t.colorsOf(palette), colors),
		Results: evaluate(colors, t.Overrides), Kind: t.Kind,
	}
}

// adjustments lists what gpsu changed to reach contrast. A palette color
// counts from its first value. A derived color counts only when gpsu fixed
// it directly. One that merely follows a raised palette color does not.
//
// Parameters:
//   - first: the colors derived from the theme's own palette.
//   - settled: the colors derived from the raised palette.
//   - final: the colors after every fix.
//
// Returns:
//   - []Adjustment: the changes in the stylesheet's order.
func adjustments(first, settled, final Colors) []Adjustment {
	direct := make(map[Token]bool, len(fixedRoles))
	for _, role := range fixedRoles {
		direct[roleToken(role)] = true
	}

	var adjusted []Adjustment

	for _, token := range tokens {
		switch {
		case direct[token] && final[token] != first[token]:
			adjusted = append(adjusted, Adjustment{Token: token, From: first[token], To: final[token]})
		case !direct[token] && final[token] != settled[token]:
			adjusted = append(adjusted, Adjustment{Token: token, From: settled[token], To: final[token]})
		default:
		}
	}

	return adjusted
}

// Palette returns a palette with every role. Each role takes the color its
// token resolved to. A copy of the theme drawn from it therefore looks the
// same.
//
// Returns:
//   - Palette: the palette.
func (r *Resolved) Palette() Palette {
	palette := make(Palette)

	for _, group := range groups {
		for _, role := range group.Roles {
			palette[role] = r.Colors[roleToken(role)]
		}
	}

	return palette
}

// Raised lists the theme's own palette colors that gpsu changed to reach
// contrast. Colors gpsu derives are left out. Adjusting them is part of
// deriving them.
//
// Returns:
//   - []Adjustment: the changes in the stylesheet's order.
func (r *Resolved) Raised() []Adjustment {
	direct := make(map[Token]bool, len(fixedRoles))
	for _, role := range fixedRoles {
		direct[roleToken(role)] = true
	}

	var raised []Adjustment

	for _, adjustment := range r.Adjusted {
		if direct[adjustment.Token] {
			raised = append(raised, adjustment)
		}
	}

	return raised
}

// Validate reports a theme gpsu cannot use.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (t *Theme) Validate() error {
	err := validateName(t.Name)
	if err != nil {
		return err
	}

	if t.Kind != Light && t.Kind != Dark {
		return refusal.Newf(ErrInvalid, "the kind must be light or dark")
	}

	err = t.Palette.validate()
	if err != nil {
		return err
	}

	for token := range t.Overrides {
		if !token.Known() {
			return refusal.Newf(ErrInvalid, "unknown token %q", token)
		}
	}

	if t.Credit != nil {
		return t.Credit.validate()
	}

	return nil
}

// colorsOf derives every token from a palette and applies the overrides.
//
// Parameters:
//   - palette: the palette.
//
// Returns:
//   - Colors: a color for every token.
func (t *Theme) colorsOf(palette Palette) Colors {
	colors := derive(t.Kind, palette)
	maps.Copy(colors, t.Overrides)

	return colors
}

// validate reports a credit gpsu cannot show.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (c *Credit) validate() error {
	for _, field := range []string{c.Author, c.License, c.Copyright, c.URL} {
		if utf8.RuneCountInString(field) > maxCredit || !printable(field) {
			return refusal.Newf(ErrInvalid, "a credit field is too long or holds control characters")
		}
	}

	if c.URL != "" {
		link, err := url.Parse(c.URL)
		if err != nil || link.Scheme != "https" || link.Host == "" {
			return refusal.Newf(ErrInvalid, "the credit's link must be an https URL")
		}
	}

	return nil
}

// validateName reports a name gpsu cannot show.
//
// Parameters:
//   - name: the name.
//
// Returns:
//   - error: [ErrInvalid] describing the problem.
func validateName(name string) error {
	switch {
	case strings.TrimSpace(name) != name || name == "":
		return refusal.Newf(ErrInvalid, "the name is empty or has spaces around it")
	case utf8.RuneCountInString(name) > MaxName:
		return refusal.Newf(ErrInvalid, "the name is longer than %d characters", MaxName)
	case !printable(name):
		return refusal.Newf(ErrInvalid, "the name holds control characters")
	default:
		return nil
	}
}

// printable reports whether text holds no control characters.
//
// Parameters:
//   - text: the text.
//
// Returns:
//   - bool: true when every character prints.
func printable(text string) bool {
	return utf8.ValidString(text) && strings.IndexFunc(text, unicode.IsControl) < 0
}
