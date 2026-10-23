// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package layout

import (
	"context"

	"github.com/nicholas-fedor/gpsu/internal/theme"
)

// Themes are the theme stylesheets a page links.
type Themes struct {
	// Scheme is "light" or "dark", or "" to follow the device. The built-in
	// stylesheet's own colors follow it until a theme's stylesheet loads.
	Scheme string

	// Sheets are the stylesheets to link.
	Sheets []Stylesheet
}

// Stylesheet is one theme's stylesheet.
type Stylesheet struct {
	// Href links to it.
	Href string

	// Media is the media query it applies under, or "" for always.
	Media string
}

// themesKey keys a request's themes in its context.
type themesKey struct{}

// Media queries of the system mode.
const (
	// lightMedia matches a device set to light.
	lightMedia = "(prefers-color-scheme: light)"

	// darkMedia matches a device set to dark.
	darkMedia = "(prefers-color-scheme: dark)"
)

// ThemesOf returns the stylesheets of a selection. The system mode links
// both themes. Each applies under its own media query.
//
// Parameters:
//   - selection: the themes to draw with.
//
// Returns:
//   - Themes: the stylesheets.
func ThemesOf(selection *theme.Selection) Themes {
	switch selection.Mode {
	case theme.ModeLight:
		return Themes{Scheme: "light", Sheets: []Stylesheet{{Href: selection.Light.Href(), Media: ""}}}
	case theme.ModeDark:
		return Themes{Scheme: "dark", Sheets: []Stylesheet{{Href: selection.Dark.Href(), Media: ""}}}
	default:
		return Themes{Scheme: "", Sheets: []Stylesheet{
			{Href: selection.Light.Href(), Media: lightMedia}, {Href: selection.Dark.Href(), Media: darkMedia},
		}}
	}
}

// WithThemes returns a context whose pages link the themes.
//
// Parameters:
//   - ctx: the request's context.
//   - themes: the stylesheets.
//
// Returns:
//   - [context.Context]: the context.
func WithThemes(ctx context.Context, themes Themes) context.Context {
	return context.WithValue(ctx, themesKey{}, themes)
}

// themesFrom returns the themes a context carries.
//
// Parameters:
//   - ctx: the context.
//
// Returns:
//   - Themes: the stylesheets, or none. A page without them draws in the
//     built-in stylesheet's colors.
func themesFrom(ctx context.Context) Themes {
	themes, found := ctx.Value(themesKey{}).(Themes)
	if !found {
		return Themes{Scheme: "", Sheets: nil}
	}

	return themes
}
