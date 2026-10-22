// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package chart draws time series as SVG on the server.
//
// A chart takes any mix of series with an axis per unit, up to three, and
// breaks a line where readings are missing. Each step's values show in a
// tooltip, and a cursor follows the pointer with CSS alone, so a chart needs
// no script and no inline style.
package chart
