// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package curve maps a control temperature to a fan speed.
//
// A [Curve] is a list of points. It interpolates linearly between them and
// holds flat beyond its ends. [Steps] adds an offset by input range. One
// example is extra degrees for a warm inlet.
package curve
