// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package layout

import "github.com/nicholas-fedor/gpsu/internal/web/ui"

// LiveUpdate is what one new sample changes on an open page.
type LiveUpdate struct {
	// Nav is the server's sidebar entry.
	Nav NavServer

	// Control is who controls the server's fans.
	Control ui.ControlView

	// Server is the server's name.
	Server string

	// AsOf says when the sample is from.
	AsOf string

	// Tiles are the server's latest readings, or nil when the page does not
	// show them.
	Tiles []ui.Tile
}
