// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package serve runs gpsu as a daemon: one controller per configured server,
// and a listener for metrics and health checks.
//
// The listener starts before any controller, so a port that is taken stops
// gpsu before it touches a fan. When the context ends, or any controller
// panics, every controller stops and hands its fans back to the iDRAC, and
// [Service.Serve] returns only after all of them have.
package serve
