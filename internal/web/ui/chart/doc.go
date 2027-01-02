// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package chart draws time series as SVG on the server.
//
// A chart takes any mix of series. Each unit gets its own axis. A chart has
// up to three axes. A line and its band break where two points lie more than
// two and a half times their usual spacing apart. Both continue across a single
// missing point. A square marks a reading between two breaks. Each step's
// values show in a tooltip. A cursor follows the pointer with CSS alone. A
// chart needs no script and no inline style.
//
// A chart fills its column. Its lines stretch to the width. Its text keeps its
// size. The server can't know the width, so container queries in the stylesheet
// decide what a narrow chart leaves out or moves.
package chart
