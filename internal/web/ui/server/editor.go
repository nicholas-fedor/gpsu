// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import "github.com/nicholas-fedor/gpsu/internal/web/ui/chart"

// CurveEditor is the page that edits a server's curve.
type CurveEditor struct {
	// Name is the server's name.
	Name string

	// CSRFToken is the session's token. Every form sends it.
	CSRFToken string

	// Reason says why the curve changes.
	Reason string

	// Unit is the temperatures' unit. An example is "°C".
	Unit string

	// Points are the draft's points in the order typed.
	Points []PointField

	// Preview draws the draft.
	Preview CurvePreview

	// ReasonMissing marks a save without a reason.
	ReasonMissing bool
}

// CurvePreview is the editor's chart of the draft and what is wrong with it.
type CurvePreview struct {
	// Problem says what is wrong with the draft, or is "".
	Problem string

	// Note says what may change the curve after it is saved, or is "".
	Note string
	// Chart draws the draft over the curve that runs now.
	Chart chart.Curve
}

// PointField is one point's fields as typed.
type PointField struct {
	// Temp is the control temperature.
	Temp string

	// Percent is the fan speed.
	Percent string

	// Invalid marks the point the problem names.
	Invalid bool
}
