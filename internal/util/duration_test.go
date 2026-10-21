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
