// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package util

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestParsePositiveDuration covers a valid duration and each kind of
// rejection: unparsable, zero, and negative.
func TestParsePositiveDuration(t *testing.T) {
	t.Parallel()

	duration, err := ParsePositiveDuration("250ms")
	require.NoError(t, err)
	assert.Equal(t, 250*time.Millisecond, duration)

	for _, text := range []string{"soon", "0s", "-1s", ""} {
		_, err := ParsePositiveDuration(text)
		require.ErrorIs(t, err, ErrNotPositiveDuration, text)
	}
}

// TestFormatDuration covers durations with and without trailing zero units.
// Each one reads back.
func TestFormatDuration(t *testing.T) {
	t.Parallel()

	for value, want := range map[time.Duration]string{
		5 * time.Second: "5s", 2 * time.Minute: "2m", 90 * time.Second: "1m30s", time.Hour: "1h",
		90 * time.Minute: "1h30m", 0: "0s", 1500 * time.Millisecond: "1.5s",
	} {
		assert.Equal(t, want, FormatDuration(value))

		parsed, err := time.ParseDuration(want)
		require.NoError(t, err)
		assert.Equal(t, value, parsed)
	}
}
