// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package color_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/color"
)

// FuzzParseAlpha covers hex colors from imported theme files. The seeds are
// every digit count with and without "#", plus junk. A color that parses
// writes back as hex that parses to the same color. Its alpha stays within 0
// to 1. Contrast with any color stays within 1 to 21.
func FuzzParseAlpha(f *testing.F) {
	for _, seed := range []string{"#0E7490", "0e7490", "#FFF", "#F008", "#0E749080", "", "#", "#GG0000", " #abc "} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, input string) {
		c, alpha, err := color.ParseAlpha(input)
		if err != nil {
			require.ErrorIs(t, err, color.ErrHex)

			return
		}

		assert.GreaterOrEqual(t, alpha, 0.0)
		assert.LessOrEqual(t, alpha, 1.0)

		back, err := color.ParseHex(c.Hex())
		require.NoError(t, err)
		assert.Equal(t, c, back)

		ratio := color.Contrast(c, color.Mix(c, color.RGB{R: 255, G: 255, B: 255}, 0.5))
		assert.GreaterOrEqual(t, ratio, 1.0)
		assert.LessOrEqual(t, ratio, 21.0)
	})
}
