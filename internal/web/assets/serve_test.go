// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package assets

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// get asks an app for a path.
//
// Parameters:
//   - t: the test.
//   - app: the app.
//   - target: the path.
//   - accept: the Accept-Encoding header's values, or nil to send none.
//
// Returns:
//   - int: the answer's status code.
//   - http.Header: its headers.
//   - []byte: its body.
func get(t *testing.T, app *fiber.App, target string, accept []string) (int, http.Header, []byte) {
	t.Helper()

	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
	if accept != nil {
		request.Header[fiber.HeaderAcceptEncoding] = accept
	}

	response, err := app.Test(request)
	require.NoError(t, err)

	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	return response.StatusCode, response.Header, body
}

// TestServe covers serving the embedded files. Each comes with its media type
// and a cache that keeps it for good. A path no file has is refused.
func TestServe(t *testing.T) {
	t.Parallel()

	app := fiber.New()
	app.Get(Prefix+"*", Serve)

	code, header, body := get(t, app, Path("app.css"), nil)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "text/css; charset=utf-8", header.Get("Content-Type"))
	assert.Equal(t, assetCacheControl, header.Get("Cache-Control"))
	assert.NotEmpty(t, body)

	code, _, _ = get(t, app, Prefix+"app.css", nil)
	assert.Equal(t, http.StatusNotFound, code)
}

// TestServeEncoding covers which form of a file each request gets. Only a
// request that asks for gzip gets it, and it holds the same contents. A cache
// is told that the answer depends on the request. A font has one form.
func TestServeEncoding(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		file     string
		accept   []string
		encoding string
		vary     string
	}{
		"browser":            {file: "app.css", accept: []string{"gzip, deflate, br, zstd"}, encoding: "gzip", vary: fiber.HeaderAcceptEncoding},
		"no header":          {file: "app.css", accept: nil, encoding: "", vary: fiber.HeaderAcceptEncoding},
		"empty header":       {file: "app.css", accept: []string{""}, encoding: "", vary: fiber.HeaderAcceptEncoding},
		"gzip refused":       {file: "app.css", accept: []string{"gzip;q=0, *"}, encoding: "", vary: fiber.HeaderAcceptEncoding},
		"other coding":       {file: "app.css", accept: []string{"br"}, encoding: "", vary: fiber.HeaderAcceptEncoding},
		"identity favored":   {file: "app.css", accept: []string{"identity, gzip;q=0.5"}, encoding: "", vary: fiber.HeaderAcceptEncoding},
		"font already small": {file: "IBMPlexMono-Regular.woff2", accept: []string{"gzip"}, encoding: "", vary: ""},
	}

	app := fiber.New()
	app.Get(Prefix+"*", Serve)

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, header, body := get(t, app, Path(tt.file), tt.accept)
			assert.Equal(t, tt.encoding, header.Get("Content-Encoding"))
			assert.Equal(t, tt.vary, header.Get("Vary"))

			if tt.encoding != "" {
				reader, err := gzip.NewReader(bytes.NewReader(body))
				require.NoError(t, err)

				body, err = io.ReadAll(reader)
				require.NoError(t, err)
			}

			asset, ok := Lookup(Path(tt.file))
			require.True(t, ok)
			assert.Equal(t, asset.Body, body)
		})
	}
}

// TestFavicon covers the icon at its fixed path. It is the embedded SVG
// icon. A browser keeps it for a day.
func TestFavicon(t *testing.T) {
	t.Parallel()

	app := fiber.New()
	app.Get("/favicon.ico", Favicon)

	code, header, body := get(t, app, "/favicon.ico", nil)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "image/svg+xml", header.Get("Content-Type"))
	assert.Equal(t, faviconCacheControl, header.Get("Cache-Control"))
	assert.Contains(t, string(body), "<svg")
}
