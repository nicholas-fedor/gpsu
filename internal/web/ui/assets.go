// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"path"
	"strings"
	"sync"
)

// Asset is one embedded file, as served.
type Asset struct {
	// ContentType is its media type.
	ContentType string

	// Body is its contents.
	Body []byte
}

// assetSet is every embedded file, by its name and by the path it is served
// at.
type assetSet struct {
	// byPath maps a served path to its file.
	byPath map[string]Asset

	// paths maps a file's name to its served path.
	paths map[string]string
}

// AssetPrefix is the path every embedded file is served under.
const AssetPrefix = "/static/"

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

// assets loads the embedded files once.
var assets = sync.OnceValue(loadAssets)

// AssetPath returns the path an embedded file is served at, which changes
// with its contents.
//
// Parameters:
//   - name: the file's name under static, such as "app.css".
//
// Returns:
//   - string: the path, or one that is never served for an unknown name.
func AssetPath(name string) string {
	served, ok := assets().paths[name]
	if !ok {
		return AssetPrefix + "missing/" + name
	}

	return served
}

// LookupAsset returns the embedded file served at a path.
//
// Parameters:
//   - served: the request's path.
//
// Returns:
//   - Asset: the file.
//   - bool: false for a path no file is served at.
func LookupAsset(served string) (Asset, bool) {
	asset, ok := assets().byPath[served]

	return asset, ok
}

// loadAssets reads the embedded files and names each by a hash of its
// contents, such as /static/app.3f2a9c0d1e2b.css.
//
// Returns:
//   - *assetSet: the files.
func loadAssets() *assetSet {
	set := &assetSet{byPath: make(map[string]Asset), paths: make(map[string]string)}

	files, _ := fs.Glob(static, "static/*") //nolint:errcheck // The pattern is constant and valid.

	for _, file := range files {
		body, err := static.ReadFile(file)
		if err != nil {
			continue
		}

		name := path.Base(file)
		ext := path.Ext(name)
		sum := sha256.Sum256(body)
		served := AssetPrefix + strings.TrimSuffix(name, ext) + "." + hex.EncodeToString(sum[:])[:hashLength] + ext

		set.paths[name] = served
		set.byPath[served] = Asset{ContentType: contentTypes[ext], Body: body}
	}

	return set
}
