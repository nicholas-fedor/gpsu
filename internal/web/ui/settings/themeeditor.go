// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

// ThemeEditor is the page that edits a theme.
type ThemeEditor struct {
	// Preview holds the colors the preview draws with, by token.
	Preview map[string]string

	// Notice confirms a change, or is "".
	Notice string

	// Error explains a change that failed, or is "".
	Error string

	// CSRFToken is the session's token.
	CSRFToken string

	// ID names the theme.
	ID string

	// Name is the theme's name.
	Name string

	// Kind is "light" or "dark".
	Kind string

	// Adjusted says what gpsu changed for contrast, or is "".
	Adjusted string

	// Tabs are the Settings tabs.
	Tabs []Tab

	// Groups are the palette's colors by group.
	Groups []ColorGroup

	// Overrides are every token with whether it is set by hand.
	Overrides []TokenField

	// Checks are the contrast checks.
	Checks []CheckRow

	// Deleting asks to confirm the theme's deletion.
	Deleting bool
}

// ColorGroup is a set of palette colors the editor shows together.
type ColorGroup struct {
	// Name is the group's heading.
	Name string

	// Fields are its colors.
	Fields []ColorField
}

// ColorField is one palette color.
type ColorField struct {
	// Name is what the form sends it as.
	Name string

	// Label names it.
	Label string

	// Value is its color as "#rrggbb".
	Value string
}

// TokenField is one token in the overrides.
type TokenField struct {
	// Token names it.
	Token string

	// Value is its color as "#rrggbb".
	Value string

	// On marks a token set by hand.
	On bool
}

// CheckRow is one contrast check.
type CheckRow struct {
	// Pair says what stands out against what.
	Pair string

	// Ratio is the lowest ratio such as "4.62:1".
	Ratio string

	// Need is the ratio WCAG 2.2 asks for such as "4.5:1".
	Need string

	// State is "pass", "adjusted", or "fails".
	State string
}
