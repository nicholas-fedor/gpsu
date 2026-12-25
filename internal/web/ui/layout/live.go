// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package layout

import (
	"slices"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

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

// LiveReload is the live update that makes the browser load the page again. A
// refresh pragma works as soon as it is inserted (HTML Standard, §4.2.5.3 "Pragma
// directives"). It names no part of the page, so any build's page takes it.
const LiveReload = `<meta http-equiv="refresh" content="0">`

// sameServers reports whether two sidebars list the same servers. Their
// statuses may differ. The live stream replaces those on their own.
//
// Parameters:
//   - shown: the servers of one.
//   - servers: the servers of the other.
//
// Returns:
//   - bool: false when a server joined or left.
func sameServers(shown, servers []NavServer) bool {
	return slices.EqualFunc(shown, servers, func(a, b NavServer) bool { return a.Name == b.Name })
}
