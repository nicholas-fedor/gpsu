// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package util

import (
	"errors"
	"fmt"
	"strings"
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

// FormatDuration writes a duration without trailing zero units. One example
// is "2m" in place of "2m0s". [time.ParseDuration] reads it back.
//
// Parameters:
//   - value: the duration.
//
// Returns:
//   - string: the duration.
func FormatDuration(value time.Duration) string {
	text := value.String()

	for _, zero := range []string{"m0s", "h0m"} {
		if strings.HasSuffix(text, zero) {
			text = strings.TrimSuffix(text, zero[1:])
		}
	}

	return text
}
