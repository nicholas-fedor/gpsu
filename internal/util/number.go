// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package util

import (
	"errors"
	"fmt"
	"math"
	"strconv"
)

// ErrNotNumber reports text that is not a finite number.
var ErrNotNumber = errors.New("not a number")

// Finite reports whether no value is NaN or infinite.
//
// Parameters:
//   - values: the numbers.
//
// Returns:
//   - bool: false when one is NaN or infinite.
func Finite(values ...float64) bool {
	for _, value := range values {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return false
		}
	}

	return true
}

// Within reports whether a value lies in a closed range. NaN lies in none. A
// check for a value below the range or above it would let NaN through.
//
// Parameters:
//   - value: the value.
//   - low: the lowest value allowed.
//   - high: the highest value allowed.
//
// Returns:
//   - bool: true when low <= value <= high.
func Within(value, low, high float64) bool {
	return value >= low && value <= high
}

// ParseNumber parses a finite number. It refuses the words "NaN" and "Inf",
// which [strconv.ParseFloat] takes.
//
// Parameters:
//   - text: the number, such as "42.5".
//
// Returns:
//   - float64: the number.
//   - error: [ErrNotNumber] for any other text.
func ParseNumber(text string) (float64, error) {
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || !Finite(value) {
		return 0, fmt.Errorf("%w: %q", ErrNotNumber, text)
	}

	return value, nil
}
