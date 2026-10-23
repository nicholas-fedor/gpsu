// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package util

import (
	"errors"
	"fmt"
	"time"
)

// ErrNotPositiveDuration reports text that is not a positive duration.
var ErrNotPositiveDuration = errors.New("not a positive duration")

// ParsePositiveDuration parses a duration that must be greater than zero. One
// example is "2s".
//
// Parameters:
//   - text: the duration text in [time.ParseDuration] syntax.
//
// Returns:
//   - [time.Duration]: the duration.
//   - error: [ErrNotPositiveDuration] for text that does not parse or is zero
//     or negative.
func ParsePositiveDuration(text string) (time.Duration, error) {
	duration, err := time.ParseDuration(text)
	if err != nil || duration <= 0 {
		return 0, fmt.Errorf("%w: %q", ErrNotPositiveDuration, text)
	}

	return duration, nil
}
