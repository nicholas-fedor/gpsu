// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/color"
)

// TestStylesheetMatches covers the fallback tokens in the web UI's
// stylesheet. Its light block is gpsu Light. Its two dark blocks are gpsu
// Dark. A page that loads no theme therefore looks the same as one that
// loads gpsu's own.
func TestStylesheetMatches(t *testing.T) {
	t.Parallel()

	sheet, err := os.ReadFile("../web/ui/styles/app.css")
	require.NoError(t, err)

	blocks := regexp.MustCompile(`\{([^{}]*--gpsu-bg:[^{}]*)\}`).FindAllStringSubmatch(string(sheet), -1)
	require.Len(t, blocks, 3)

	declaration := regexp.MustCompile(`--gpsu-([a-z0-9-]+):\s*(#[0-9A-Fa-f]{6});`)

	for i, want := range []Colors{gpsuColors(Light), gpsuColors(Dark), gpsuColors(Dark)} {
		got := Colors{}

		for _, match := range declaration.FindAllStringSubmatch(blocks[i][1], -1) {
			c, err := color.ParseHex(match[2])
			require.NoError(t, err)

			got[Token(match[1])] = c
		}

		assert.Equal(t, want, got, "block %d", i)
	}
}

// TestGPSUThemes covers gpsu's own themes. They draw their colors exactly.
// They pass every check without a change. Their palettes hold every role.
func TestGPSUThemes(t *testing.T) {
	t.Parallel()

	for _, kind := range []Kind{Light, Dark} {
		gpsu, found := BuiltinTheme(DefaultID(kind))
		require.True(t, found)
		require.NoError(t, gpsu.Validate())
		assert.Equal(t, DefaultID(kind), gpsu.ID)
		assert.Equal(t, Builtin, gpsu.Source)

		resolved := gpsu.Resolve()
		assert.Equal(t, gpsuColors(kind), resolved.Colors)
		assert.Empty(t, resolved.Adjusted)

		for _, result := range resolved.Results {
			assert.True(t, result.Passes(), "%s %s at %.2f", kind, result.Check.Foreground, result.Ratio)
			assert.True(t, result.Overridden)
		}

		for _, group := range Groups() {
			for _, role := range group.Roles {
				assert.Contains(t, gpsu.Palette, role)
			}
		}
	}

	assert.Equal(t, LightID, DefaultID(Light))
	assert.Equal(t, DarkID, DefaultID(Dark))
}

// TestBuiltins covers the themes gpsu ships. gpsu's own come first and the
// rest follow by name. Every theme loads with an ID and passes every check
// once gpsu fixes it. A bundled theme from someone else credits them. A
// caller's changes to a copy never reach the shipped theme.
func TestBuiltins(t *testing.T) {
	t.Parallel()

	themes := Builtins()
	require.GreaterOrEqual(t, len(themes), 2)
	assert.Equal(t, LightID, themes[0].ID)
	assert.Equal(t, DarkID, themes[1].ID)

	for i, builtin := range themes {
		assert.Equal(t, Builtin, builtin.Source)
		require.NoError(t, builtin.Validate(), builtin.ID)

		if i > 2 {
			assert.LessOrEqual(t, strings.ToLower(themes[i-1].Name), strings.ToLower(builtin.Name))
		}

		if i >= 2 {
			require.NotNil(t, builtin.Credit, builtin.ID)
			assert.NotEmpty(t, builtin.Credit.Copyright, builtin.ID)
			assert.Empty(t, builtin.Overrides, "%s draws from its palette", builtin.ID)
		}

		resolved := builtin.Resolve()
		for _, result := range resolved.Results {
			assert.True(t, result.Passes(), "%s %s at %.2f", builtin.ID, result.Check.Foreground, result.Ratio)
		}
	}

	themes[0].Palette[RoleAccent] = white
	themes[0].Overrides[Accent] = white

	again, found := BuiltinTheme(LightID)
	require.True(t, found)
	assert.NotEqual(t, white, again.Palette[RoleAccent])
	assert.NotEqual(t, white, again.Overrides[Accent])

	_, found = BuiltinTheme("nope")
	assert.False(t, found)
}

// TestClone covers copying a theme. The copy's palette, overrides, and
// credit are its own.
func TestClone(t *testing.T) {
	t.Parallel()

	original := validTheme()
	original.Overrides = Colors{Accent: white}

	clone := original.Clone()
	clone.Palette[RoleAccent] = black
	clone.Overrides[Accent] = black
	clone.Credit.Author = "Someone else"

	assert.NotEqual(t, black, original.Palette[RoleAccent])
	assert.Equal(t, white, original.Overrides[Accent])
	assert.Equal(t, "Someone", original.Credit.Author)

	original.Credit = nil
	assert.Nil(t, original.Clone().Credit)
}

// TestNotices covers the third-party notices that ship with gpsu. Every
// bundled theme from someone else is named there with its copyright line.
// That keeps the notices in step with the themes.
func TestNotices(t *testing.T) {
	t.Parallel()

	notices, err := os.ReadFile("../../THIRD_PARTY_NOTICES.md")
	require.NoError(t, err)

	for _, builtin := range Builtins()[2:] {
		assert.Contains(t, string(notices), builtin.Name, builtin.ID)
		assert.Contains(t, string(notices), "Copyright: "+builtin.Credit.Copyright+"\n", builtin.ID)
	}
}
