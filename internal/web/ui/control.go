// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

// ControlView is who controls a server's fans.
type ControlView struct {
	// Server is the server's name.
	Server string

	// Label says who. An example is "Curve · 11%".
	Label string

	// Detail says more. It may say when an override ends.
	Detail string

	// Tone is how it reads at a glance.
	Tone Tone
}
