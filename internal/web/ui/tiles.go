// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

// Tile is one latest reading.
type Tile struct {
	// Gauge shows the reading against its handoff limit, or is nil.
	Gauge *Gauge

	// Label names the reading.
	Label string

	// Value is the reading, or "–" without one.
	Value string

	// Unit is its unit.
	Unit string

	// Note says more. It may give its handoff limit.
	Note string
}

// Gauge is a reading's place between nothing and past its handoff limit.
type Gauge struct {
	// Fill is how much of the track the reading fills from 0 to 100.
	Fill float64

	// Mark is where the handoff limit stands on the track from 0 to 100.
	Mark float64
}
