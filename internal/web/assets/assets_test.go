// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package assets

import (
	"bytes"
	"os"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/theme"
)

// TestAssets covers the embedded files. Each is served with its media type
// under a name with a hash of its contents. An unknown one is never served.
func TestAssets(t *testing.T) {
	t.Parallel()

	for name, contentType := range map[string]string{
		"app.css":                   "text/css; charset=utf-8",
		"htmx.min.js":               "text/javascript; charset=utf-8",
		"hx-sse.min.js":             "text/javascript; charset=utf-8",
		"feed.js":                   "text/javascript; charset=utf-8",
		"favicon.svg":               "image/svg+xml",
		"IBMPlexMono-Regular.woff2": "font/woff2",
	} {
		served := Path(name)
		assert.Regexp(t, `^/static/[A-Za-z.-]+\.[0-9a-f]{12}\.[a-z0-9]+$`, served, name)

		asset, ok := Lookup(served)
		require.True(t, ok, name)
		assert.Equal(t, contentType, asset.ContentType, name)
		assert.NotEmpty(t, asset.Body, name)
	}

	missing := Path("nothing.css")
	assert.Equal(t, "/static/missing/nothing.css", missing)

	_, ok := Lookup(missing)
	assert.False(t, ok)

	_, ok = Lookup("/static/app.css")
	assert.False(t, ok, "only the hashed name is served")
}

// TestCompress covers compressing a file. One that gzip does not make smaller
// has no compressed form.
func TestCompress(t *testing.T) {
	t.Parallel()

	body := bytes.Repeat([]byte("fan "), 100)
	zipped := compress(body)
	assert.NotEmpty(t, zipped)
	assert.Less(t, len(zipped), len(body))
	assert.Nil(t, compress([]byte("fan")))
}

// TestStylesheetFonts covers the fonts the stylesheet loads. Each url() names
// a font's served path. The bare file name is never left behind.
func TestStylesheetFonts(t *testing.T) {
	t.Parallel()

	sheet, ok := Lookup(Path("app.css"))
	require.True(t, ok)

	for _, font := range []string{"IBMPlexMono-Light.woff2", "IBMPlexMono-Regular.woff2", "IBMPlexMono-Medium.woff2"} {
		assert.Contains(t, string(sheet.Body), `url("`+Path(font)+`")`, font)
		assert.NotContains(t, string(sheet.Body), "("+font, font)
	}
}

// TestResolveURLs covers the addresses of a stylesheet. One that names an
// embedded file points at its served path, quoted or not. Any other stays as
// it is.
func TestResolveURLs(t *testing.T) {
	t.Parallel()

	set := &assetSet{byPath: nil, paths: map[string]string{"font.woff2": "/static/font.0123456789ab.woff2"}}

	for sheet, want := range map[string]string{
		`src:url(font.woff2)`:      `src:url("/static/font.0123456789ab.woff2")`,
		`src: url( "font.woff2" )`: `src: url("/static/font.0123456789ab.woff2")`,
		`src:url('font.woff2')`:    `src:url("/static/font.0123456789ab.woff2")`,
		`src:url(other.woff2)`:     `src:url(other.woff2)`,
		`background:url(data:x)`:   `background:url(data:x)`,
	} {
		assert.Equal(t, want, string(set.resolveURLs([]byte(sheet))), sheet)
	}
}

// TestFaviconColors covers the icons' two color schemes. A light page gets
// gpsu Light's accent tile with its on-accent rotor. A dark page gets gpsu
// Dark's. A marked icon's mark sits on the tile, so it takes the other
// theme's status color to stand out from it. The README shows the plain icon.
func TestFaviconColors(t *testing.T) {
	t.Parallel()

	scheme := regexp.MustCompile(`\.tile\{fill:(#[0-9A-F]{6})\}\.rotor\{fill:(#[0-9A-F]{6})\}(?:\.mark\{fill:(#[0-9A-F]{6})\})?`)
	themes := []string{theme.LightID, theme.DarkID}

	for name, mark := range map[string]theme.Token{"favicon.svg": "", "favicon-warn.svg": theme.Warn, "favicon-critical.svg": theme.Critical} {
		icon, ok := Lookup(Path(name))
		require.True(t, ok, name)

		fills := scheme.FindAllStringSubmatch(string(icon.Body), -1)
		require.Len(t, fills, 2, "%s has a light scheme and a dark one", name)

		for i, id := range themes {
			colors := resolved(t, id)
			assert.Equal(t, colors[theme.Accent].Hex(), fills[i][1], "%s tile in %s", name, id)
			assert.Equal(t, colors[theme.OnAccent].Hex(), fills[i][2], "%s rotor in %s", name, id)

			if mark != "" {
				other := resolved(t, themes[len(themes)-1-i])
				assert.Equal(t, other[mark].Hex(), fills[i][3], "%s mark in %s", name, id)
			}
		}
	}

	icon, _ := Lookup(Path("favicon.svg"))

	readme, err := os.ReadFile("../../../.github/assets/logo.svg")
	require.NoError(t, err)
	assert.Equal(t, string(icon.Body), string(readme), "the README shows the web UI's icon")
}

// resolved returns the colors of one of gpsu's own themes.
//
// Parameters:
//   - t: the test.
//   - id: the theme's ID.
//
// Returns:
//   - theme.Colors: its colors.
func resolved(t *testing.T, id string) theme.Colors {
	t.Helper()

	gpsu, found := theme.BuiltinTheme(id)
	require.True(t, found, id)

	return gpsu.Resolve().Colors
}
