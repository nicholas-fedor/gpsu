// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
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
)

// ErrInvalid reports a theme gpsu cannot use.
var ErrInvalid = errors.New("theme: invalid theme")

// Resolve derives every token, raises the colors that fall short of
// contrast, and applies the overrides.
//
// Returns:
//   - Resolved: the colors with what gpsu changed and every check.
func (t *Theme) Resolve() Resolved {
	colors := derive(t.Kind, t.Palette)
	maps.Copy(colors, t.Overrides)

	adjusted := fix(colors, t.Overrides)

	return Resolved{Colors: colors, Adjusted: adjusted, Results: evaluate(colors, t.Overrides), Kind: t.Kind}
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
		return fmt.Errorf("%w: the kind must be light or dark", ErrInvalid)
	}

	err = t.Palette.validate()
	if err != nil {
		return err
	}

	for token := range t.Overrides {
		if !token.Known() {
			return fmt.Errorf("%w: unknown token %q", ErrInvalid, token)
		}
	}

	if t.Credit != nil {
		return t.Credit.validate()
	}

	return nil
}

// validate reports a credit gpsu cannot show.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (c *Credit) validate() error {
	for _, field := range []string{c.Author, c.License, c.Copyright, c.URL} {
		if utf8.RuneCountInString(field) > maxCredit || !printable(field) {
			return fmt.Errorf("%w: a credit field is too long or holds control characters", ErrInvalid)
		}
	}

	if c.URL != "" {
		link, err := url.Parse(c.URL)
		if err != nil || link.Scheme != "https" || link.Host == "" {
			return fmt.Errorf("%w: the credit's link must be an https URL", ErrInvalid)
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
		return fmt.Errorf("%w: the name is empty or has spaces around it", ErrInvalid)
	case utf8.RuneCountInString(name) > MaxName:
		return fmt.Errorf("%w: the name is longer than %d characters", ErrInvalid, MaxName)
	case !printable(name):
		return fmt.Errorf("%w: the name holds control characters", ErrInvalid)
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
