// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package control decides and applies each server's fan speed.
//
// A [Policy] turns one set of sensor readings into a [Decision]: a fan speed
// from its curve, or a handoff to the iDRAC when a temperature crosses a
// limit or a required reading is missing. Templates provide ready policies,
// including one that reproduces the R730xd's legacy fan script exactly.
package control
