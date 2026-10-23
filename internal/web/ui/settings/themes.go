// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

// Themes is the Themes settings page.
type Themes struct {
	// Deleting is the theme whose deletion waits for confirmation, or nil.
	Deleting *ThemeRow

	// Import is the import dialog, or nil when it is closed.
	Import *ThemeImport

	// Notice confirms a change, or is "".
	Notice string

	// Error explains a change that failed, or is "".
	Error string

	// CSRFToken is the session's token.
	CSRFToken string

	// Summary counts the themes.
	Summary string

	// Tabs are the Settings tabs.
	Tabs []Tab

	// Rows are the themes.
	Rows []ThemeRow

	// Defaults is the form of the site's default themes.
	Defaults ThemeDefaults
}

// ThemeRow is one theme in the list.
type ThemeRow struct {
	// Credit names who made the theme, or is nil.
	Credit *ThemeCredit

	// ID names the theme in links.
	ID string

	// Name is the theme's name.
	Name string

	// Note says when it is a default, or is "".
	Note string

	// Kind is "Light" or "Dark".
	Kind string

	// Source is where it came from such as "Built in".
	Source string

	// Fixed says how many colors gpsu raised for contrast, or is "".
	Fixed string

	// Swatches are a few of its colors as hex.
	Swatches []string

	// Builtin marks a theme gpsu ships. It cannot be edited or deleted.
	Builtin bool
}

// ThemeCredit names who made a bundled theme.
type ThemeCredit struct {
	// Line is the author and the license.
	Line string

	// Copyright is the copyright line.
	Copyright string

	// URL links to the theme's home, or is "".
	URL string

	// Host is the link's text.
	Host string
}

// ThemeDefaults is the form of the site's default themes.
type ThemeDefaults struct {
	// Mode is the chosen mode.
	Mode string

	// Light is the chosen light theme's ID.
	Light string

	// Dark is the chosen dark theme's ID.
	Dark string

	// LightOptions are the light themes.
	LightOptions []Option

	// DarkOptions are the dark themes.
	DarkOptions []Option
}

// ThemeImport is the dialog that imports a theme file. It first asks for the
// file. It then shows what gpsu read before the admin imports it.
type ThemeImport struct {
	// Error explains why the file could not be read or imported, or is "".
	Error string

	// Name is the theme's name. The admin may change it.
	Name string

	// Kind is "light" or "dark". The admin may change it.
	Kind string

	// Notice says how gpsu read the file and what it raised for contrast.
	Notice string

	// Document is the theme as a gpsu theme file, or "" before a file is read.
	Document string

	// Swatches are a few of its colors as hex.
	Swatches []string
}
