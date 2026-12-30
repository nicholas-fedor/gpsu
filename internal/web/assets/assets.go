// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package assets

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"io/fs"
	"path"
	"regexp"
	"strings"
	"sync"
)

// Asset is one embedded file as it is served.
type Asset struct {
	// ContentType is its media type.
	ContentType string

	// Body is its contents.
	Body []byte

	// Gzipped is its contents compressed with gzip. It is nil for a file that
	// gzip does not make smaller, such as a font.
	Gzipped []byte
}

// assetSet is every embedded file. It finds each by its name and by the path
// it is served at.
type assetSet struct {
	// byPath maps a served path to its file.
	byPath map[string]Asset

	// paths maps a file's name to its served path.
	paths map[string]string
}

// Prefix is the path every embedded file is served under.
const Prefix = "/static/"

// hashLength is how many hex digits of a file's SHA-256 its name carries.
const hashLength = 12

// static holds the stylesheet, scripts, and images.
//
//go:embed static
var static embed.FS

// contentTypes maps the embedded files' extensions to their media types.
var contentTypes = map[string]string{
	".css":   "text/css; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".svg":   "image/svg+xml",
	".woff2": "font/woff2",
}

// cssURL finds a url() in a stylesheet. Its second group is the address.
var cssURL = regexp.MustCompile(`url\(\s*(["']?)([^"')\s]+)["']?\s*\)`)

// assets loads the embedded files once.
var assets = sync.OnceValue(loadAssets)

// Path returns the path an embedded file is served at. The path changes with
// its contents.
//
// Parameters:
//   - name: the file's name under static, such as "app.css".
//
// Returns:
//   - string: the path, or one that is never served for an unknown name.
func Path(name string) string {
	served, ok := assets().paths[name]
	if !ok {
		return Prefix + "missing/" + name
	}

	return served
}

// Lookup returns the embedded file served at a path.
//
// Parameters:
//   - served: the request's path.
//
// Returns:
//   - Asset: the file.
//   - bool: false for a path no file is served at.
func Lookup(served string) (Asset, bool) {
	asset, ok := assets().byPath[served]

	return asset, ok
}

// loadAssets reads the embedded files and names each by a hash of its
// contents. An example is /static/app.3f2a9c0d1e2b.css. A stylesheet names
// the fonts it loads by their file names. Every other file is therefore named
// first. Each stylesheet then points its url() addresses at their served
// paths before its own hash is taken. A changed font thus renames the
// stylesheet that loads it.
//
// Returns:
//   - *assetSet: the files.
func loadAssets() *assetSet {
	set := &assetSet{byPath: make(map[string]Asset), paths: make(map[string]string)}

	files, _ := fs.Glob(static, "static/*") //nolint:errcheck // The pattern is constant and valid.

	for _, stylesheets := range []bool{false, true} {
		for _, file := range files {
			if (path.Ext(file) == ".css") != stylesheets {
				continue
			}

			body, err := static.ReadFile(file)
			if err != nil {
				continue
			}

			if stylesheets {
				body = set.resolveURLs(body)
			}

			name := path.Base(file)
			ext := path.Ext(name)
			sum := sha256.Sum256(body)
			served := Prefix + strings.TrimSuffix(name, ext) + "." + hex.EncodeToString(sum[:])[:hashLength] + ext

			set.paths[name] = served
			set.byPath[served] = Asset{ContentType: contentTypes[ext], Body: body, Gzipped: compress(body)}
		}
	}

	return set
}

// compress compresses a file with gzip.
//
// Parameters:
//   - body: the file's contents.
//
// Returns:
//   - []byte: the compressed contents, or nil when they are not smaller.
func compress(body []byte) []byte {
	var zipped bytes.Buffer

	writer := gzip.NewWriter(&zipped)
	_, err := writer.Write(body)

	err = errors.Join(err, writer.Close())
	if err != nil || zipped.Len() >= len(body) {
		return nil
	}

	return zipped.Bytes()
}

// resolveURLs points each url() of a stylesheet that names an embedded file
// at the path the file is served at. Any other address stays as it is.
//
// Parameters:
//   - sheet: the stylesheet.
//
// Returns:
//   - []byte: the stylesheet with its addresses resolved.
func (s *assetSet) resolveURLs(sheet []byte) []byte {
	return cssURL.ReplaceAllFunc(sheet, func(match []byte) []byte {
		served, ok := s.paths[string(cssURL.FindSubmatch(match)[2])]
		if !ok {
			return match
		}

		return []byte(`url("` + served + `")`)
	})
}
