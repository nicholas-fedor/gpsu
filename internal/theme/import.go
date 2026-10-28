// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"bytes"
	"encoding/json"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// Format is a theme file's format.
type Format string

// File is a theme read from a file.
type File struct {
	// Theme is the theme. Its source is [Imported] and it has no ID.
	Theme Theme

	// Format is the format the file was read as.
	Format Format
}

// Formats gpsu imports.
const (
	// FormatGPSU is a gpsu theme file.
	FormatGPSU Format = "gpsu theme"

	// FormatWindowsTerminal is a Windows Terminal color scheme.
	FormatWindowsTerminal Format = "Windows Terminal"

	// FormatGhostty is a Ghostty theme.
	FormatGhostty Format = "Ghostty"

	// FormatITerm2 is an iTerm2 color preset.
	FormatITerm2 Format = "iTerm2"

	// FormatVSCode is a VS Code color theme.
	FormatVSCode Format = "VS Code"
)

// Import limits.
const (
	// MaxImport is the largest theme file gpsu reads.
	MaxImport = 1 << 20

	// darkBelow is the OKLab lightness under which a background counts as
	// dark.
	darkBelow = 0.5
)

// byteOrderMark starts some UTF-8 files.
var byteOrderMark = []byte{0xEF, 0xBB, 0xBF}

// Import reads a theme file. It tells the format by the file's content. A
// file that opens with a comment holds JSON with comments. The
// theme takes the file's own name, or the file name without its extension.
// A file that does not say whether it is light or dark is read by its
// background's lightness.
//
// Parameters:
//   - fileName: the uploaded file's name.
//   - data: the file.
//
// Returns:
//   - File: the theme and the format it was read as.
//   - error: [ErrInvalid] for a file gpsu cannot read as a theme.
func Import(fileName string, data []byte) (File, error) {
	content, err := contentOf(data)
	if err != nil {
		return File{}, err
	}

	var read File

	switch content[0] {
	case '<':
		read, err = importScheme(FormatITerm2, readITerm2)(content)
	case '{':
		read, err = importJSON(content)
	default:
		read, err = importScheme(FormatGhostty, readGhostty)(content)
	}

	if err != nil {
		return File{}, err
	}

	if read.Theme.Name == "" {
		read.Theme.Name = cleanName(strings.TrimSuffix(path.Base(fileName), path.Ext(fileName)))
	}

	if read.Theme.Name == "" {
		read.Theme.Name = "Imported theme"
	}

	read.Theme.ID, read.Theme.Source = "", Imported

	err = read.Theme.Validate()
	if err != nil {
		return File{}, err
	}

	return read, nil
}

// contentOf returns a theme file's content without a byte order mark, a
// leading comment, or space around it.
//
// Parameters:
//   - data: the file.
//
// Returns:
//   - []byte: the content. It is not empty.
//   - error: [ErrInvalid] for a file that is too large, not text, or empty.
func contentOf(data []byte) ([]byte, error) {
	if len(data) > MaxImport {
		return nil, refusal.Newf(ErrInvalid, "the file is larger than 1 MiB")
	}

	if !utf8.Valid(data) {
		return nil, refusal.Newf(ErrInvalid, "the file is not text")
	}

	content := bytes.TrimSpace(bytes.TrimPrefix(data, byteOrderMark))
	if bytes.HasPrefix(content, []byte("/")) {
		content = bytes.TrimSpace(stripJSONC(content))
	}

	if len(content) == 0 {
		return nil, refusal.Newf(ErrInvalid, "the file is empty")
	}

	return content, nil
}

// importJSON reads a theme file that holds JSON: a gpsu theme, a VS Code
// theme, or a Windows Terminal scheme.
//
// Parameters:
//   - content: the file.
//
// Returns:
//   - File: the theme, perhaps without a name.
//   - error: [ErrInvalid] for JSON that is none of them.
func importJSON(content []byte) (File, error) {
	plain := stripJSONC(content)

	var fields map[string]json.RawMessage

	err := json.Unmarshal(plain, &fields)
	if err != nil {
		return File{}, refusal.Newf(ErrInvalid, "the file is not valid JSON")
	}

	switch {
	case textOf(fields["format"]) == formatName:
		decoded, decodeErr := Decode(plain)

		return File{Theme: decoded, Format: FormatGPSU}, decodeErr
	case hasAny(fields, "colors", "workbench.colorCustomizations", "include", "tokenColors"):
		name, palette, readErr := readEditor(plain)
		if readErr != nil {
			return File{}, readErr
		}

		return File{Theme: themeOf(cleanName(name), "", palette), Format: FormatVSCode}, nil
	case hasAny(fields, "schemes", "background"):
		return importScheme(FormatWindowsTerminal, func([]byte) (scheme, error) {
			return readWindowsTerminal(fields)
		})(content)
	default:
		return File{}, refusal.Newf(ErrInvalid, "the file is JSON but not a theme gpsu knows")
	}
}

// hasAny reports whether JSON fields hold any of some keys.
//
// Parameters:
//   - fields: the fields.
//   - keys: the keys.
//
// Returns:
//   - bool: true when one of the keys is there.
func hasAny(fields map[string]json.RawMessage, keys ...string) bool {
	for _, key := range keys {
		if _, found := fields[key]; found {
			return true
		}
	}

	return false
}

// importScheme returns an importer of a terminal scheme's format.
//
// Parameters:
//   - format: the format.
//   - read: reads the format's scheme.
//
// Returns:
//   - func([]byte) (File, error): reads a file of the format into a
//     theme, perhaps without a name.
func importScheme(format Format, read func([]byte) (scheme, error)) func([]byte) (File, error) {
	return func(content []byte) (File, error) {
		terminal, err := read(content)
		if err != nil {
			return File{}, err
		}

		return File{Theme: themeOf(cleanName(terminal.name), "", terminal.palette()), Format: format}, nil
	}
}

// themeOf builds an imported theme. A kind of "" is read from the cards'
// lightness.
//
// Parameters:
//   - name: the theme's name, or "".
//   - kind: light or dark, or "".
//   - palette: the palette.
//
// Returns:
//   - Theme: the theme.
func themeOf(name string, kind Kind, palette Palette) Theme {
	if kind == "" {
		kind = Light
		if palette[RoleSurface].Lightness() < darkBelow {
			kind = Dark
		}
	}

	return Theme{
		Palette: palette, Overrides: nil, Credit: nil, ID: "", Name: name, Kind: kind, Source: Imported,
	}
}

// cleanName makes a name from a file fit for a theme. It drops control
// characters, trims spaces, and cuts it to [MaxName] characters.
//
// Parameters:
//   - name: the name.
//
// Returns:
//   - string: the clean name, perhaps "".
func cleanName(name string) string {
	cleaned := []rune(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}

		return r
	}, strings.ToValidUTF8(name, "")))

	if len(cleaned) > MaxName {
		cleaned = cleaned[:MaxName]
	}

	return strings.TrimSpace(string(cleaned))
}
