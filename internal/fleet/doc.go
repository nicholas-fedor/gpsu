// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package fleet runs a controller for each server while gpsu runs. Servers
// join and leave without a restart.
//
// A server that leaves has its controller stopped first. The controller then
// hands the fans back to the iDRAC and closes its session. A server that is
// replaced leaves before its replacement joins. Two controllers therefore
// never run for one server. A panic in any controller stops the whole fleet
// once that controller has handed its fans back.
//
// [Observer] values hear of each server that joins or leaves. They keep
// whatever state they hold for each server. Everything else looks servers up
// in the fleet when it needs them.
package fleet
