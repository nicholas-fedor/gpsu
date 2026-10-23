// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/chart"
)

// View is one server's page. It shows who controls the fans and the latest
// readings. It also shows the curve, the limits, and the history.
type View struct {
	// History is its history chart, or nil without readings.
	History *chart.Chart

	// Curve is the curve it runs with its revisions.
	Curve *CurveCard

	// Override is the override form, or nil for a role that may not set
	// one.
	Override *OverrideForm

	// Active is the override in effect, or nil.
	Active *ActiveOverride

	// Confirm asks to confirm an override, or is nil.
	Confirm *OverrideConfirm

	// Control is who controls its fans.
	Control ui.ControlView

	// Name is the server's name.
	Name string

	// Summary describes its policy and limits in a sentence.
	Summary string

	// Error says why the last change failed, or is "".
	Error string

	// CSRFToken is the session's token. Every change sends it.
	CSRFToken string

	// Tiles are its latest readings.
	Tiles []ui.Tile

	// Limits are its policy and limits from the configuration file.
	Limits []Limit

	// Ranges are the history's range tabs.
	Ranges []Range
}

// Limit is one row of a server's policy and limits.
type Limit struct {
	// Label names it.
	Label string

	// Value is its value.
	Value string
}

// Range is one range of a history chart.
type Range struct {
	// Label names the range. An example is "24 h".
	Label string

	// Href links to the page with the range.
	Href string

	// Active marks the range shown.
	Active bool
}
