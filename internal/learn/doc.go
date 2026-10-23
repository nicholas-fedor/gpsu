// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package learn proposes a quieter or safer curve from a server's readings.
//
// It models the hottest CPU in steady state as the inlet temperature plus
// the power times a thermal resistance. The resistance depends on the fan
// speed. It falls as the fans speed up. The fit is therefore kept from
// rising.
//
// The steps are pure functions:
//
//   - [Steady] finds the windows where the fan speed held and the readings
//     settled.
//   - [Fit] fits the resistance at each fan speed seen in those windows.
//   - [Propose] moves each curve point toward the slowest speed that keeps
//     the hottest CPU under a target.
//
// A proposal moves each point by a bounded step. It never leaves the hard
// limits. The speed never falls as the temperature rises. A point without
// enough readings stays where it is.
package learn
