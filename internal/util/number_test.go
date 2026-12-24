// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package util

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFinite covers finite numbers and one that is NaN or infinite among
// them.
func TestFinite(t *testing.T) {
	t.Parallel()

	assert.True(t, Finite())
	assert.True(t, Finite(0, -40, math.MaxFloat64))

	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		assert.False(t, Finite(1, value, 2), "%g", value)
	}
}

// TestWithin covers both ends of a range and values outside it. NaN is outside
// every range, and so is any value when a bound is NaN.
func TestWithin(t *testing.T) {
	t.Parallel()

	for _, value := range []float64{0, 42.5, 100} {
		assert.True(t, Within(value, 0, 100), "%g", value)
	}

	for _, value := range []float64{-0.1, 100.1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		assert.False(t, Within(value, 0, 100), "%g", value)
	}

	assert.False(t, Within(50, math.NaN(), 100))
	assert.False(t, Within(50, 0, math.NaN()))
}

// TestParseNumber covers numbers and text that is none. Each spelling of NaN
// and infinity that Go reads is refused. So is a number too large to hold.
func TestParseNumber(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]float64{"42.5": 42.5, "-3": -3, "0": 0, "1e2": 100} {
		got, err := ParseNumber(text)
		require.NoError(t, err, text)
		assert.InDelta(t, want, got, 0, text)
	}

	for _, text := range []string{"", "low", "4 2", "NaN", "nan", "Inf", "+inf", "-Infinity", "1e999"} {
		_, err := ParseNumber(text)
		require.ErrorIs(t, err, ErrNotNumber, text)
	}
}
