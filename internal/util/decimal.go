// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package util

import (
	"math"
	"strconv"
)

// OneDecimal writes a number rounded to at most one decimal.
//
// Parameters:
//   - value: the number.
//
// Returns:
//   - string: the text, such as "76.5" or "39".
func OneDecimal(value float64) string {
	const tenths = 10

	return strconv.FormatFloat(math.Round(value*tenths)/tenths, 'f', -1, 64)
}
