// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"bufio"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"strconv"
	"strings"

	"github.com/nicholas-fedor/gpsu/internal/color"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// scheme is a terminal's color scheme: a background, a foreground, and the
// 16 ANSI colors.
type scheme struct {
	// ansi holds the ANSI colors that are set, by index.
	ansi map[int]color.RGB

	// name is the scheme's own name, or "".
	name string

	// background is the background.
	background color.RGB

	// foreground is the text.
	foreground color.RGB

	// hasBackground reports that the scheme sets a background.
	hasBackground bool

	// hasForeground reports that the scheme sets a foreground.
	hasForeground bool
}

// plistNode is one element of an Apple property list.
type plistNode struct {
	// XMLName is the element's name such as "dict" or "real".
	XMLName xml.Name

	// Text is the element's text.
	Text string `xml:",chardata"` //nolint:tagliatelle // Text has no name in XML.

	// Nodes are the element's children.
	Nodes []plistNode `xml:",any"` //nolint:tagliatelle // Children match by position, not by name.
}

// ANSI color indexes.
const (
	// ansiRed is red.
	ansiRed = 1

	// ansiGreen is green.
	ansiGreen = 2

	// ansiYellow is yellow.
	ansiYellow = 3

	// ansiBlue is blue.
	ansiBlue = 4

	// ansiMagenta is magenta.
	ansiMagenta = 5

	// ansiCyan is cyan.
	ansiCyan = 6

	// ansiBrightBlack is bright black, a gray.
	ansiBrightBlack = 8

	// ansiBrightYellow is bright yellow.
	ansiBrightYellow = 11

	// ansiBrightMagenta is bright magenta.
	ansiBrightMagenta = 13

	// ansiColors is how many ANSI colors a scheme has.
	ansiColors = 16
)

// windowsNames are the ANSI colors' keys in a Windows Terminal scheme.
var windowsNames = []string{
	"black", "red", "green", "yellow", "blue", "purple", "cyan", "white",
	"brightBlack", "brightRed", "brightGreen", "brightYellow",
	"brightBlue", "brightPurple", "brightCyan", "brightWhite",
}

// schemeRoles map palette roles to the ANSI colors that set them.
var schemeRoles = []struct {
	// role is the palette role.
	role Role

	// index is the ANSI color.
	index int
}{
	{role: RoleAccent, index: ansiBlue},
	{role: RoleOK, index: ansiGreen},
	{role: RoleWarn, index: ansiYellow},
	{role: RoleCritical, index: ansiRed},
	{role: RoleInfo, index: ansiCyan},
	{role: RoleCPU1, index: ansiCyan},
	{role: RoleCPU2, index: ansiMagenta},
	{role: RoleInlet, index: ansiGreen},
	{role: RoleExhaust, index: ansiBrightYellow},
	{role: RoleFan, index: ansiBrightBlack},
	{role: RolePower, index: ansiBrightMagenta},
}

// readWindowsTerminal reads a Windows Terminal color scheme. That is one
// scheme object, or a settings file whose first scheme is taken.
//
// Parameters:
//   - fields: the file's top-level fields.
//
// Returns:
//   - scheme: the scheme.
//   - error: [ErrInvalid] for a scheme without a background or a
//     foreground.
func readWindowsTerminal(fields map[string]json.RawMessage) (scheme, error) {
	if raw, found := fields["schemes"]; found {
		var schemes []map[string]json.RawMessage

		err := json.Unmarshal(raw, &schemes)
		if err != nil || len(schemes) == 0 {
			return scheme{}, refusal.Newf(ErrInvalid, "the settings file holds no color scheme")
		}

		fields = schemes[0]
	}

	read := newScheme()

	read.name = textOf(fields["name"])
	read.setBackground(textOf(fields["background"]))
	read.setForeground(textOf(fields["foreground"]))

	for index, key := range windowsNames {
		read.setANSI(index, textOf(fields[key]))
	}

	err := read.check()

	return read, err
}

// readGhostty reads a Ghostty theme file of "key = value" lines.
//
// Parameters:
//   - data: the file.
//
// Returns:
//   - scheme: the scheme.
//   - error: [ErrInvalid] for a scheme without a background or a
//     foreground.
func readGhostty(data []byte) (scheme, error) {
	read := newScheme()
	lines := bufio.NewScanner(bytes.NewReader(data))

	for lines.Scan() {
		key, value, found := strings.Cut(lines.Text(), "=")

		key, value = strings.TrimSpace(key), strings.TrimSpace(value)

		switch {
		case !found || strings.HasPrefix(key, "#"):
		case key == "background":
			read.setBackground(value)
		case key == "foreground":
			read.setForeground(value)
		case key == "palette":
			number, hex, _ := strings.Cut(value, "=")

			index, err := strconv.Atoi(strings.TrimSpace(number))
			if err == nil {
				read.setANSI(index, strings.TrimSpace(hex))
			}
		default:
		}
	}

	err := read.check()

	return read, err
}

// readITerm2 reads an iTerm2 .itermcolors property list. A color in the
// Display P3 space is converted to sRGB. A color without a space is taken as
// sRGB.
//
// Parameters:
//   - data: the file.
//
// Returns:
//   - scheme: the scheme.
//   - error: [ErrInvalid] for a file that is not a property list of colors.
func readITerm2(data []byte) (scheme, error) {
	var root plistNode

	err := xml.Unmarshal(data, &root) //nolint:musttag // XMLName needs no tag. The rest have theirs.
	if err != nil || root.XMLName.Local != "plist" || len(root.Nodes) != 1 || root.Nodes[0].XMLName.Local != "dict" {
		return scheme{}, refusal.Newf(ErrInvalid, "not an iTerm2 color file")
	}

	read := newScheme()

	for key, value := range pairs(root.Nodes[0]) {
		c, ok := plistColor(value)
		if ok {
			read.setITerm2(key, c)
		}
	}

	err = read.check()

	return read, err
}

// textOf reads a JSON string. Anything else gives "".
//
// Parameters:
//   - raw: the JSON value.
//
// Returns:
//   - string: the string, or "".
func textOf(raw json.RawMessage) string {
	var value string

	err := json.Unmarshal(raw, &value)
	if err != nil {
		return ""
	}

	return value
}

// newScheme returns a scheme with no colors set.
//
// Returns:
//   - scheme: the scheme.
func newScheme() scheme {
	return scheme{
		ansi: map[int]color.RGB{}, name: "", background: color.RGB{}, foreground: color.RGB{},
		hasBackground: false, hasForeground: false,
	}
}

// pairs walks a property list dict's keys with their values.
//
// Parameters:
//   - dict: the dict.
//
// Returns:
//   - func(func(string, plistNode) bool): the pairs in order.
func pairs(dict plistNode) func(func(string, plistNode) bool) {
	return func(yield func(string, plistNode) bool) {
		for i := 0; i+1 < len(dict.Nodes); i += 2 {
			if dict.Nodes[i].XMLName.Local != "key" {
				continue
			}

			if !yield(strings.TrimSpace(dict.Nodes[i].Text), dict.Nodes[i+1]) {
				return
			}
		}
	}
}

// plistColor reads an iTerm2 color dict.
//
// Parameters:
//   - node: the dict.
//
// Returns:
//   - color.RGB: the color.
//   - bool: false for a node that is not a color.
func plistColor(node plistNode) (color.RGB, bool) {
	if node.XMLName.Local != "dict" {
		return color.RGB{}, false
	}

	values := map[string]string{}
	for key, value := range pairs(node) {
		values[key] = strings.TrimSpace(value.Text)
	}

	red, redErr := strconv.ParseFloat(values["Red Component"], 64)
	green, greenErr := strconv.ParseFloat(values["Green Component"], 64)
	blue, blueErr := strconv.ParseFloat(values["Blue Component"], 64)

	if redErr != nil || greenErr != nil || blueErr != nil {
		return color.RGB{}, false
	}

	if values["Color Space"] == "P3" {
		return color.FromP3(red, green, blue), true
	}

	return color.FromUnit(red, green, blue), true
}

// check reports a scheme gpsu cannot draw with.
//
// Returns:
//   - error: [ErrInvalid] for a scheme without a background or a
//     foreground.
func (s *scheme) check() error {
	if !s.hasBackground || !s.hasForeground {
		return refusal.Newf(ErrInvalid, "the file sets no background or no foreground color")
	}

	return nil
}

// palette maps the scheme to a palette. The background is the cards and the
// foreground is the text. Blue is the accent. The status and chart colors
// take their nearest ANSI colors. A role whose color the scheme lacks is
// left for gpsu to derive.
//
// Returns:
//   - Palette: the palette.
func (s *scheme) palette() Palette {
	palette := make(Palette, len(schemeRoles)+2) //nolint:mnd // The cards and the text.

	palette[RoleSurface], palette[RoleText] = s.background, s.foreground

	for _, mapping := range schemeRoles {
		if c, found := s.ansi[mapping.index]; found {
			palette[mapping.role] = c
		}
	}

	if _, found := palette[RoleAccent]; !found {
		palette[RoleAccent] = s.foreground
	}

	return palette
}

// setANSI sets an ANSI color from text. Text that is not a color leaves it
// unset.
//
// Parameters:
//   - index: the color's index.
//   - text: the color such as "#282a36" or "282a36".
func (s *scheme) setANSI(index int, text string) {
	c, err := color.ParseHex(text)
	if err == nil && index >= 0 && index < ansiColors {
		s.ansi[index] = c
	}
}

// setBackground sets the background from text.
//
// Parameters:
//   - text: the color.
func (s *scheme) setBackground(text string) {
	c, err := color.ParseHex(text)
	if err == nil {
		s.background, s.hasBackground = c, true
	}
}

// setForeground sets the foreground from text.
//
// Parameters:
//   - text: the color.
func (s *scheme) setForeground(text string) {
	c, err := color.ParseHex(text)
	if err == nil {
		s.foreground, s.hasForeground = c, true
	}
}

// setITerm2 sets a color from an iTerm2 preset's key. A key gpsu does not
// use is left out.
//
// Parameters:
//   - key: the key such as "Ansi 4 Color".
//   - value: the color.
func (s *scheme) setITerm2(key string, value color.RGB) {
	switch {
	case key == "Background Color":
		s.background, s.hasBackground = value, true
	case key == "Foreground Color":
		s.foreground, s.hasForeground = value, true
	case strings.HasPrefix(key, "Ansi ") && strings.HasSuffix(key, " Color"):
		index, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(key, "Ansi "), " Color"))
		if err == nil && index >= 0 && index < ansiColors {
			s.ansi[index] = value
		}
	default:
	}
}
