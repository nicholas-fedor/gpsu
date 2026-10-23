// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEncodeDecode covers the gpsu theme file. A theme writes and reads back
// the same without its ID or source.
func TestEncodeDecode(t *testing.T) {
	t.Parallel()

	night := validTheme()
	night.ID = "t1"
	night.Overrides = Colors{AccentHover: white}

	back, err := Decode(Encode(&night))
	require.NoError(t, err)

	night.ID, night.Source = "", ""
	assert.Equal(t, night, back)
}

// TestEncodeLayout covers how an exported file reads. Its header comes first.
// The palette follows the editor's order. A theme without overrides or a
// credit leaves them out.
func TestEncodeLayout(t *testing.T) {
	t.Parallel()

	night := validTheme()
	night.Credit = nil
	night.Palette[RoleBackground] = black

	assert.JSONEq(t, `{
  "format": "gpsu-theme",
  "version": 1,
  "name": "Night",
  "kind": "dark",
  "palette": {
    "background": "#000000",
    "surface": "#282A36",
    "text": "#F8F8F2",
    "accent": "#BD93F9"
  }
}
`, string(Encode(&night)))

	assert.Equal(t, "{}", object(nil, ""))
}

// TestDecodeRefuses covers files that are not gpsu themes. That covers bad
// JSON, unknown fields, a second document, another format or version, bad
// colors, and an invalid theme.
func TestDecodeRefuses(t *testing.T) {
	t.Parallel()

	palette := `"palette":{"surface":"#000000","text":"#FFFFFF","accent":"#00FFFF"}`

	for name, file := range map[string]string{
		"json":    `{`,
		"unknown": `{"format":"gpsu-theme","version":1,"name":"N","kind":"dark",` + palette + `,"extra":1}`,
		"second":  `{"format":"gpsu-theme","version":1,"name":"N","kind":"dark",` + palette + `} {}`,
		"format":  `{"format":"other","version":1,"name":"N","kind":"dark",` + palette + `}`,
		"version": `{"format":"gpsu-theme","version":2,"name":"N","kind":"dark",` + palette + `}`,
		"color":   `{"format":"gpsu-theme","version":1,"name":"N","kind":"dark","palette":{"surface":"black"}}`,
		"invalid": `{"format":"gpsu-theme","version":1,"name":"N","kind":"dim",` + palette + `}`,
	} {
		_, err := Decode([]byte(file))
		require.ErrorIs(t, err, ErrInvalid, name)
	}

	_, err := Decode([]byte(`{"format":"gpsu-theme","version":1,"name":"N","kind":"dark",` + palette + `}`))
	require.NoError(t, err)
}
