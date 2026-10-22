// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package stream serves the pages' live stream.
//
// Each new sample becomes fragments of HTML sent as server-sent events. htmx
// swaps them into the open page. They update the sidebar and who controls the
// sample's server. When that server's page is open they also update its tiles.
package stream
