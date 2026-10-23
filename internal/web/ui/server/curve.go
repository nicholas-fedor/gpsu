// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import "github.com/nicholas-fedor/gpsu/internal/web/ui/chart"

// CurveCard is the curve a server runs with its revisions.
type CurveCard struct {
	// Chart draws the curve, or is nil.
	Chart *chart.Curve

	// Running says what runs. An example is "Revision 3".
	Running string

	// Revisions list the latest revisions from newest to oldest.
	Revisions []Revision

	// Pinned reports a curve learning leaves alone.
	Pinned bool

	// Learning reports that gpsu may propose revisions.
	Learning bool

	// Configured reports that the configured curve runs.
	Configured bool

	// CanChange reports that the caller may roll back and pin.
	CanChange bool
}

// Revision is one revision of a server's curve.
type Revision struct {
	// ID identifies it.
	ID string

	// Date is when it was made.
	Date string

	// Reason says why.
	Reason string

	// Author is who made it.
	Author string

	// Running reports the revision the server runs.
	Running bool
}
