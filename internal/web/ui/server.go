// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import "github.com/nicholas-fedor/gpsu/internal/web/ui/chart"

// ServerPage is one server's page: who controls its fans, its readings, its
// curve and limits, and its history.
type ServerPage struct {
	// History is its history chart, or nil without readings.
	History *chart.Chart

	// Curve is its fan curve.
	Curve *chart.Curve

	// Override is the override form, or nil for a role that may not set
	// one.
	Override *OverrideForm

	// Active is the override in effect, or nil.
	Active *ActiveOverride

	// Confirm asks to confirm an override, or is nil.
	Confirm *OverrideConfirm

	// Control is who controls its fans.
	Control ControlView

	// Name is the server's name.
	Name string

	// Summary describes its policy and limits in a sentence.
	Summary string

	// Error says why the last change failed, or is "".
	Error string

	// CSRFToken is the session's token, sent with every change.
	CSRFToken string

	// Tiles are its latest readings.
	Tiles []Tile

	// Limits are its policy and limits, from the configuration file.
	Limits []Limit

	// Ranges are the history's range tabs.
	Ranges []RangeTab
}

// Tile is one latest reading.
type Tile struct {
	// Gauge shows the reading against its hand-off limit, or is nil.
	Gauge *Gauge

	// Label names the reading.
	Label string

	// Value is the reading, or "–" without one.
	Value string

	// Unit is its unit.
	Unit string

	// Note says more, such as its hand-off limit.
	Note string
}

// Gauge is a reading's place between nothing and past its hand-off limit.
type Gauge struct {
	// Fill is how much of the track the reading fills, from 0 to 100.
	Fill float64

	// Mark is where the hand-off limit stands on the track, from 0 to 100.
	Mark float64
}

// Limit is one row of a server's policy and limits.
type Limit struct {
	// Label names it.
	Label string

	// Value is its value.
	Value string
}

// RangeTab is one range of a history chart.
type RangeTab struct {
	// Label names the range, such as "24 h".
	Label string

	// Href links to the page with the range.
	Href string

	// Active marks the range shown.
	Active bool
}
