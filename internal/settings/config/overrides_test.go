// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestOverrideSettings covers the override settings. Left out, the longest
// override takes its default. A value within bounds applies, and one out of
// bounds is refused.
func TestOverrideSettings(t *testing.T) {
	t.Parallel()

	longest, err := OverrideSettings{}.Resolve()
	require.NoError(t, err)
	assert.Equal(t, DefaultLongestOverride, longest)

	longest, err = OverrideSettings{Longest: new(8 * time.Hour)}.Resolve()
	require.NoError(t, err)
	assert.Equal(t, 8*time.Hour, longest)

	for _, bad := range []time.Duration{30 * time.Minute, 8 * 24 * time.Hour} {
		_, err = OverrideSettings{Longest: new(bad)}.Resolve()
		require.ErrorIs(t, err, ErrInvalidSetting, "%+v", bad)
	}
}
