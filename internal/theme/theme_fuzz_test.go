// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/theme"
)

// FuzzImport covers theme files from uploads. The seeds are one file of each
// format, a gpsu theme, and broken files. A file either fails with
// [theme.ErrInvalid] or gives a valid imported theme. That theme resolves to
// a stylesheet with every token. It writes as a gpsu theme file that reads
// back the same.
func FuzzImport(f *testing.F) {
	dracula, _ := theme.BuiltinTheme("dracula")

	for _, seed := range []string{
		string(theme.Encode(&dracula)),
		`{"name":"W","background":"#282A36","foreground":"#F8F8F2","blue":"#BD93F9","red":"#FF5555"}`,
		"palette = 4=#bd93f9\nbackground = 282a36\nforeground = f8f8f2\n",
		`<plist><dict><key>Background Color</key><dict><key>Red Component</key><real>0.1</real>` +
			`<key>Green Component</key><real>0.1</real><key>Blue Component</key><real>0.2</real></dict>` +
			`<key>Foreground Color</key><dict><key>Red Component</key><real>1</real>` +
			`<key>Green Component</key><real>1</real><key>Blue Component</key><real>1</real>` +
			`<key>Color Space</key><string>P3</string></dict></dict></plist>`,
		`{/* c */"colors":{"editor.background":"#1e1e1e","editor.foreground":"#d4d4d4ff",},}`,
		"{", "<", "", "\xff",
	} {
		f.Add("seed.json", seed)
	}

	f.Fuzz(func(t *testing.T, name, data string) {
		read, err := theme.Import(name, []byte(data))
		if err != nil {
			require.ErrorIs(t, err, theme.ErrInvalid)

			return
		}

		require.NoError(t, read.Theme.Validate())
		assert.Equal(t, theme.Imported, read.Theme.Source)

		resolved := read.Theme.Resolve()
		assert.Equal(t, len(theme.AllTokens()), strings.Count(string(resolved.CSS()), "--gpsu-"))

		back, err := theme.Decode(theme.Encode(&read.Theme))
		require.NoError(t, err)
		assert.Equal(t, read.Theme.Palette, back.Palette)
		assert.Equal(t, read.Theme.Name, back.Name)
	})
}
