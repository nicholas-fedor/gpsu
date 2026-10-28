// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"encoding/json"

	"github.com/nicholas-fedor/gpsu/internal/color"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// editorTheme is the part of a VS Code color theme gpsu reads.
type editorTheme struct {
	// Colors are the workbench colors by ID. A value that is not a string is
	// left unread.
	Colors map[string]json.RawMessage `json:"colors"`

	// Customizations are the workbench colors of a settings file.
	Customizations map[string]json.RawMessage `json:"workbench.colorCustomizations"` //nolint:tagliatelle // VS Code's.

	// Name is the theme's name.
	Name string `json:"name"`

	// Include names a theme file this one builds on.
	Include string `json:"include"`
}

// editorRoles map palette roles to the workbench colors that set them, in
// order of preference.
var editorRoles = []struct {
	// role is the palette role.
	role Role

	// keys are the workbench color IDs to try.
	keys []string
}{
	{role: RoleBackground, keys: []string{"sideBar.background", "panel.background"}},
	{role: RoleNav, keys: []string{"activityBar.background"}},
	{role: RoleAccent, keys: []string{"textLink.foreground", "focusBorder", "button.background", "terminal.ansiBlue"}},
	{role: RoleOK, keys: []string{"terminal.ansiGreen", "gitDecoration.addedResourceForeground", "charts.green"}},
	{role: RoleWarn, keys: []string{"editorWarning.foreground", "terminal.ansiYellow", "charts.yellow"}},
	{role: RoleCritical, keys: []string{"editorError.foreground", "errorForeground", "terminal.ansiRed"}},
	{role: RoleInfo, keys: []string{"editorInfo.foreground", "terminal.ansiCyan", "charts.blue"}},
	{role: RoleCPU1, keys: []string{"terminal.ansiCyan", "charts.blue"}},
	{role: RoleCPU2, keys: []string{"terminal.ansiMagenta", "charts.purple"}},
	{role: RoleInlet, keys: []string{"terminal.ansiGreen", "charts.green"}},
	{role: RoleExhaust, keys: []string{"charts.orange", "terminal.ansiBrightYellow", "terminal.ansiYellow"}},
	{role: RoleFan, keys: []string{"terminal.ansiBrightBlack", "descriptionForeground"}},
	{role: RolePower, keys: []string{"terminal.ansiBrightMagenta", "terminal.ansiMagenta"}},
}

// readEditor reads a VS Code color theme or a settings file's color
// customizations. A color with alpha is drawn over the editor's
// background. A theme that only builds on another file cannot be read
// alone. The theme's type is not read. It is often missing and sometimes
// wrong. The background's lightness decides instead.
//
// Parameters:
//   - data: the theme as JSON.
//
// Returns:
//   - string: the theme's name, or "".
//   - Palette: the palette.
//   - error: [ErrInvalid] for a theme without an editor background.
func readEditor(data []byte) (string, Palette, error) {
	var file editorTheme

	err := json.Unmarshal(data, &file)
	if err != nil {
		return "", nil, refusal.Wrap(ErrInvalid, "the file is not a VS Code theme", err)
	}

	raw := file.Colors
	if len(raw) == 0 {
		raw = file.Customizations
	}

	colors := make(map[string]string, len(raw))
	for key, value := range raw {
		colors[key] = textOf(value)
	}

	palette, err := editorPalette(colors, file.Include)
	if err != nil {
		return "", nil, err
	}

	return file.Name, palette, nil
}

// editorPalette maps a VS Code theme's colors to a palette.
//
// Parameters:
//   - colors: the workbench colors by ID.
//   - include: the theme file this one builds on, or "".
//
// Returns:
//   - Palette: the palette.
//   - error: [ErrInvalid] for colors without a background or a text color.
func editorPalette(colors map[string]string, include string) (Palette, error) {
	surface, ok := first(colors, []string{"editor.background", "terminal.background"}, color.RGB{})
	if !ok && include != "" {
		return nil, refusal.Newf(ErrInvalid, "the theme builds on %s, so import the theme it includes", include)
	}

	if !ok {
		return nil, refusal.Newf(ErrInvalid, "the theme sets no editor background")
	}

	text, ok := first(colors, []string{"editor.foreground", "foreground", "terminal.foreground"}, surface)
	if !ok {
		return nil, refusal.Newf(ErrInvalid, "the theme sets no text color")
	}

	palette := make(Palette, len(editorRoles)+2) //nolint:mnd // The cards and the text.

	palette[RoleSurface], palette[RoleText], palette[RoleAccent] = surface, text, text

	for _, mapping := range editorRoles {
		if c, found := first(colors, mapping.keys, surface); found {
			palette[mapping.role] = c
		}
	}

	return palette, nil
}

// first reads the first of several colors a theme sets.
//
// Parameters:
//   - colors: the colors by ID.
//   - keys: the IDs in order of preference.
//   - background: what a color with alpha is drawn over.
//
// Returns:
//   - color.RGB: the color.
//   - bool: false when the theme sets none of them.
func first(colors map[string]string, keys []string, background color.RGB) (color.RGB, bool) {
	for _, key := range keys {
		if c, found := opaque(colors, key, background); found {
			return c, true
		}
	}

	return color.RGB{}, false
}

// opaque reads a color from a theme's colors. A color with alpha is drawn
// over a background.
//
// Parameters:
//   - colors: the colors by ID.
//   - key: the ID.
//   - background: what a color with alpha is drawn over.
//
// Returns:
//   - color.RGB: the color.
//   - bool: false when the theme does not set it as a color.
func opaque(colors map[string]string, key string, background color.RGB) (color.RGB, bool) {
	c, alpha, err := color.ParseAlpha(colors[key])
	if err != nil {
		return color.RGB{}, false
	}

	return color.Over(c, alpha, background), true
}
