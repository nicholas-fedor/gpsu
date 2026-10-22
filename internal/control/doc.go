// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package control decides and applies each server's fan speed.
//
// A [Policy] turns one set of sensor readings into a [Decision]. A decision is
// either a fan speed from the policy's curve or a handoff to the iDRAC. A
// handoff happens when a temperature crosses a limit or a required reading is
// missing. Templates provide ready policies. One of them reproduces the
// R730xd's legacy fan script exactly.
package control
