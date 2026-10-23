// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestChoice covers the choices gpsu stores. An empty field means the
// site's default. An unknown mode or an overlong ID is refused.
func TestChoice(t *testing.T) {
	t.Parallel()

	for _, valid := range []Choice{{}, DefaultChoice(), {Mode: ModeDark, Light: "", Dark: "dracula"}} {
		require.NoError(t, valid.Validate())
	}

	for _, invalid := range []Choice{
		{Mode: "dim", Light: "", Dark: ""},
		{Mode: "", Light: strings.Repeat("x", maxID+1), Dark: ""},
	} {
		require.ErrorIs(t, invalid.Validate(), ErrInvalid)
	}

	assert.Equal(t, Choice{Mode: ModeSystem, Light: LightID, Dark: DarkID}, DefaultChoice())
}
