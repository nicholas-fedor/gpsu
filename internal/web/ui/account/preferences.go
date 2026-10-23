// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

// Preferences is the preferences form.
type Preferences struct {
	// Mode is the chosen mode: system, light, or dark.
	Mode string

	// LightTheme is the chosen light theme's ID, or "" for the site's.
	LightTheme string

	// DarkTheme is the chosen dark theme's ID, or "" for the site's.
	DarkTheme string

	// Temperature is the chosen temperature unit.
	Temperature string

	// Clock is the chosen clock.
	Clock string

	// TimeZone is the chosen time zone, or "" for the server's.
	TimeZone string

	// StartDashboard is the chosen start dashboard's ID, or "".
	StartDashboard string

	// DefaultRange is the chosen default chart range.
	DefaultRange string

	// Zones are the time zones to choose from.
	Zones []Option

	// Dashboards are the dashboards to start on.
	Dashboards []Option

	// Ranges are the chart ranges the role may choose.
	Ranges []Option

	// LightThemes are the light themes to choose from.
	LightThemes []Option

	// DarkThemes are the dark themes to choose from.
	DarkThemes []Option

	// Live reports that pages update as readings arrive.
	Live bool
}

// Option is one choice of a select or a set of radio buttons.
type Option struct {
	// Value is what the form sends.
	Value string

	// Label is what the user sees.
	Label string
}
