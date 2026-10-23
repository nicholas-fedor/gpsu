// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/color"
)

// Theme files of each format, holding Dracula's colors.
const (
	// windowsScheme is a Windows Terminal scheme.
	windowsScheme = `{
  "name": "Dracula",
  "background": "#282A36", "foreground": "#F8F8F2",
  "black": "#21222C", "red": "#FF5555", "green": "#50FA7B", "yellow": "#F1FA8C", "blue": "#BD93F9",
  "purple": "#FF79C6", "cyan": "#8BE9FD", "white": "#F8F8F2", "brightBlack": "#6272A4", "brightRed": "#FF6E6E",
  "brightGreen": "#69FF94", "brightYellow": "#FFFFA5", "brightBlue": "#D6ACFF", "brightPurple": "#FF92DF",
  "brightCyan": "#A4FFFF", "brightWhite": "#FFFFFF", "cursorColor": "#F8F8F2"
}`

	// ghosttyTheme is a Ghostty theme.
	ghosttyTheme = `# Dracula
palette = 0=#21222c
palette = 1=#ff5555
palette = 2=#50fa7b
palette = 3=#f1fa8c
palette = 4=#bd93f9
palette = 5=#ff79c6
palette = 6=#8be9fd
palette = 8=#6272a4
palette = x=#000000
background = 282a36
foreground = f8f8f2
cursor-color = f8f8f2
`

	// itermColors is an iTerm2 color preset. Its blue is in Display P3.
	itermColors = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Ansi 1 Color</key>
	<dict>
		<key>Blue Component</key><real>0.333</real>
		<key>Color Space</key><string>sRGB</string>
		<key>Green Component</key><real>0.333</real>
		<key>Red Component</key><real>1</real>
	</dict>
	<key>Ansi 4 Color</key>
	<dict>
		<key>Blue Component</key><real>0.23534</real>
		<key>Color Space</key><string>P3</string>
		<key>Green Component</key><real>0.408678</real>
		<key>Red Component</key><real>0.570855</real>
	</dict>
	<key>Ansi 20 Color</key>
	<dict>
		<key>Blue Component</key><real>0</real><key>Green Component</key><real>0</real><key>Red Component</key><real>0</real>
	</dict>
	<key>Bold Color</key>
	<string>not a color</string>
	<key>Background Color</key>
	<dict>
		<key>Blue Component</key><real>0.2117647</real>
		<key>Green Component</key><real>0.1647059</real>
		<key>Red Component</key><real>0.1568627</real>
	</dict>
	<key>Foreground Color</key>
	<dict>
		<key>Blue Component</key><real>0.9490196</real>
		<key>Green Component</key><real>0.972549</real>
		<key>Red Component</key><real>0.972549</real>
	</dict>
</dict>
</plist>`

	// editorThemeFile is a VS Code color theme with comments, trailing
	// commas, and a color with alpha.
	editorThemeFile = `{
	// Dracula for the editor
	"$schema": "vscode://schemas/color-theme",
	"name": "Dracula Pro-ish",
	"type": "dark",
	"colors": {
		"editor.background": "#282A36",
		"editor.foreground": "#F8F8F2", /* the text */
		"sideBar.background": "#21222C",
		"activityBar.background": "#191A21",
		"button.background": "#BD93F980",
		"editorError.foreground": "#FF5555",
		"terminal.ansiGreen": "#50FA7B",
		"url": "https://example.com/not//a/comment",
	},
	"tokenColors": [],
}`
)

// TestImport covers each format gpsu imports. Each gives the theme's
// background as the cards and its foreground as the text. A terminal
// scheme's blue is the accent. A Display P3 color converts to sRGB. A VS
// Code color with alpha is drawn over the background.
func TestImport(t *testing.T) {
	t.Parallel()

	surface, text := color.RGB{R: 0x28, G: 0x2A, B: 0x36}, color.RGB{R: 0xF8, G: 0xF8, B: 0xF2}

	for _, test := range []struct {
		accent color.RGB
		file   string
		data   string
		name   string
		format Format
	}{
		{
			accent: color.RGB{R: 0xBD, G: 0x93, B: 0xF9}, file: "dracula.json", data: windowsScheme, name: "Dracula",
			format: FormatWindowsTerminal,
		},
		{
			accent: color.RGB{R: 0xBD, G: 0x93, B: 0xF9}, file: "Dracula", data: ghosttyTheme, name: "Dracula",
			format: FormatGhostty,
		},
		{
			accent: color.RGB{R: 0x99, G: 0x66, B: 0x33}, file: "Dracula Night.itermcolors", data: itermColors,
			name: "Dracula Night", format: FormatITerm2,
		},
		{
			accent: color.Over(color.RGB{R: 0xBD, G: 0x93, B: 0xF9}, 128.0/255, surface), file: "theme.json",
			data: "\uFEFF" + editorThemeFile, name: "Dracula Pro-ish", format: FormatVSCode,
		},
		{
			accent: color.RGB{R: 0xBD, G: 0x93, B: 0xF9}, file: "settings.json",
			data: `{"schemes": [` + windowsScheme + `], "profiles": {}}`, name: "Dracula", format: FormatWindowsTerminal,
		},
	} {
		read, err := Import(test.file, []byte(test.data))
		require.NoError(t, err, test.file)

		assert.Equal(t, test.format, read.Format, test.file)
		assert.Equal(t, test.name, read.Theme.Name, test.file)
		assert.Equal(t, Dark, read.Theme.Kind, test.file)
		assert.Equal(t, Imported, read.Theme.Source, test.file)
		assert.Empty(t, read.Theme.ID, test.file)
		assert.Equal(t, surface, read.Theme.Palette[RoleSurface], test.file)
		assert.Equal(t, text, read.Theme.Palette[RoleText], test.file)
		assert.Equal(t, test.accent, read.Theme.Palette[RoleAccent], test.file)
	}
}

// TestImportGPSU covers a gpsu theme file. It reads back as written with its
// credit. Comments are allowed.
func TestImportGPSU(t *testing.T) {
	t.Parallel()

	dracula, _ := BuiltinTheme("dracula")

	read, err := Import("x.json", append([]byte("// exported\n"), Encode(&dracula)...))
	require.NoError(t, err)
	assert.Equal(t, FormatGPSU, read.Format)
	assert.Equal(t, dracula.Palette, read.Theme.Palette)
	assert.Equal(t, dracula.Credit, read.Theme.Credit)
	assert.Equal(t, Imported, read.Theme.Source)
}

// TestImportDetails covers how an import fills in what a file leaves out. A
// light background gives a light theme. A dark background gives a dark
// theme whatever a VS Code type says. A color that is not a string is left
// unread. A scheme without blue takes its text as the accent. A name with
// control characters is cleaned. A file without a usable name is "Imported
// theme".
func TestImportDetails(t *testing.T) {
	t.Parallel()

	read, err := Import("Paper\x07.conf", []byte("background = #ffffff\nforeground = #222222\n"))
	require.NoError(t, err)
	assert.Equal(t, Light, read.Theme.Kind)
	assert.Equal(t, "Paper", read.Theme.Name)
	assert.Equal(t, read.Theme.Palette[RoleText], read.Theme.Palette[RoleAccent])

	read, err = Import("x.json", []byte(`{"type": "light", "colors": {"editor.background": "#101010",
		"foreground": "#eeeeee", "symbolIcon.colorForeground": ["not", "a", "color"]}}`))
	require.NoError(t, err)
	assert.Equal(t, Dark, read.Theme.Kind, "the background decides, not the type")
	assert.Equal(t, "x", read.Theme.Name)

	read, err = Import(".json", []byte(`{"workbench.colorCustomizations": {"terminal.background": "#000000", "terminal.foreground": "#ffffff"}}`))
	require.NoError(t, err)
	assert.Equal(t, "Imported theme", read.Theme.Name)
	assert.Equal(t, FormatVSCode, read.Format)

	long, err := Import(strings.Repeat("n", 100)+".conf", []byte("background = #000000\nforeground = #ffffff\n"))
	require.NoError(t, err)
	assert.Len(t, []rune(long.Theme.Name), MaxName)
}

// TestImportRefuses covers files gpsu cannot read as themes. Each is refused
// with [ErrInvalid] and a reason.
func TestImportRefuses(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		data   string
		reason string
	}{
		"empty":         {data: "  \n", reason: "empty"},
		"binary":        {data: "\xff\xfe", reason: "not text"},
		"too large":     {data: strings.Repeat("a", MaxImport+1), reason: "larger than 1 MiB"},
		"bad json":      {data: "{", reason: "not valid JSON"},
		"other json":    {data: `{"hello": "world"}`, reason: "not a theme gpsu knows"},
		"include":       {data: `{"include": "./dark_plus.json", "colors": {}}`, reason: "builds on ./dark_plus.json"},
		"tokens only":   {data: `{"include": "./dark_vs.json", "tokenColors": []}`, reason: "builds on ./dark_vs.json"},
		"no background": {data: `{"colors": {"editor.foreground": "#ffffff"}}`, reason: "no editor background"},
		"no text":       {data: `{"colors": {"editor.background": "#000000"}}`, reason: "no text color"},
		"no schemes":    {data: `{"schemes": []}`, reason: "no color scheme"},
		"no foreground": {data: `{"background": "#000000"}`, reason: "no background or no foreground"},
		"ghostty":       {data: "font-size = 12\n", reason: "no background or no foreground"},
		"plist":         {data: "<plist><array/></plist>", reason: "not an iTerm2 color file"},
		"html":          {data: "<html></html>", reason: "not an iTerm2 color file"},
		"gpsu":          {data: `{"format": "gpsu-theme", "version": 9}`, reason: "version 1"},
	} {
		_, err := Import("x", []byte(test.data))
		require.ErrorIs(t, err, ErrInvalid, name)
		assert.ErrorContains(t, err, test.reason, name)
	}
}
