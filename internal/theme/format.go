// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// document is a theme as a gpsu theme file holds it.
type document struct {
	// Palette is the theme's own colors.
	Palette Palette `json:"palette"`

	// Overrides are tokens set by hand.
	Overrides Colors `json:"overrides,omitempty"`

	// Credit names who made the theme.
	Credit *Credit `json:"credit,omitempty"`

	// Format marks the file as a gpsu theme.
	Format string `json:"format"`

	// Name is the theme's name.
	Name string `json:"name"`

	// Kind is light or dark.
	Kind Kind `json:"kind"`

	// Version is the format's version.
	Version int `json:"version"`
}

// The gpsu theme file format.
const (
	// formatName marks a gpsu theme file.
	formatName = "gpsu-theme"

	// formatVersion is the format's version.
	formatVersion = 1
)

// Encode writes a theme as a gpsu theme file. The file lists the palette in
// the editor's order and the overrides in the stylesheet's order. A person
// can therefore read and compare it.
//
// Parameters:
//   - theme: the theme.
//
// Returns:
//   - []byte: the file.
func Encode(theme *Theme) []byte {
	members := []string{
		member("format", formatName), `"version": ` + strconv.Itoa(formatVersion), member("name", theme.Name),
		member("kind", string(theme.Kind)),
	}

	var palette []string

	for _, group := range groups {
		for _, role := range group.Roles {
			if c, found := theme.Palette[role]; found {
				palette = append(palette, member(string(role), c.Hex()))
			}
		}
	}

	members = append(members, `"palette": `+object(palette, "  "))

	var overrides []string

	for _, token := range tokens {
		if c, found := theme.Overrides[token]; found {
			overrides = append(overrides, member(string(token), c.Hex()))
		}
	}

	if len(overrides) > 0 {
		members = append(members, `"overrides": `+object(overrides, "  "))
	}

	if theme.Credit != nil {
		members = append(members, `"credit": `+object([]string{
			member("author", theme.Credit.Author), member("license", theme.Credit.License),
			member("copyright", theme.Credit.Copyright), member("url", theme.Credit.URL),
		}, "  "))
	}

	return []byte(object(members, "") + "\n")
}

// Decode reads a gpsu theme file. It refuses unknown fields and anything
// after the theme.
//
// Parameters:
//   - data: the file.
//
// Returns:
//   - Theme: the theme without an ID or a source.
//   - error: [ErrInvalid] for a file that is not a valid gpsu theme.
func Decode(data []byte) (Theme, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()

	var doc document

	err := decoder.Decode(&doc)
	if err != nil {
		return Theme{}, refusal.Wrap(ErrInvalid, "the file is not a gpsu theme file", err)
	}

	if !errors.Is(decoder.Decode(&struct{}{}), io.EOF) {
		return Theme{}, refusal.Newf(ErrInvalid, "the file holds more than one theme")
	}

	if doc.Format != formatName || doc.Version != formatVersion {
		return Theme{}, refusal.Newf(ErrInvalid, "not a gpsu theme file of version %d", formatVersion)
	}

	decoded := Theme{
		Palette: doc.Palette, Overrides: doc.Overrides, Credit: doc.Credit, ID: "", Name: doc.Name, Kind: doc.Kind,
		Source: "",
	}

	err = decoded.Validate()
	if err != nil {
		return Theme{}, err
	}

	return decoded, nil
}

// member writes one JSON object member with a string value.
//
// Parameters:
//   - key: the member's name.
//   - value: its value.
//
// Returns:
//   - string: the member such as "name": "Night".
func member(key, value string) string {
	name, _ := json.Marshal(key)
	text, _ := json.Marshal(value)

	return string(name) + ": " + string(text)
}

// object writes JSON object members one to a line.
//
// Parameters:
//   - members: the members.
//   - indent: the indent of the object's own line.
//
// Returns:
//   - string: the object.
func object(members []string, indent string) string {
	if len(members) == 0 {
		return "{}"
	}

	inner := indent + "  "

	return "{\n" + inner + strings.Join(members, ",\n"+inner) + "\n" + indent + "}"
}
