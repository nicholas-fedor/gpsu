// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package assets

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestServe covers serving the embedded files. Each comes with its media type
// and a cache that keeps it for good. A path no file has is refused.
func TestServe(t *testing.T) {
	t.Parallel()

	app := fiber.New()
	app.Get(Prefix+"*", Serve)

	get := func(target string) (int, http.Header, string) {
		response, err := app.Test(httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody))
		require.NoError(t, err)

		defer response.Body.Close()

		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)

		return response.StatusCode, response.Header, string(body)
	}

	code, header, body := get(Path("app.css"))
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "text/css; charset=utf-8", header.Get("Content-Type"))
	assert.Equal(t, assetCacheControl, header.Get("Cache-Control"))
	assert.NotEmpty(t, body)

	code, _, _ = get(Prefix + "app.css")
	assert.Equal(t, http.StatusNotFound, code)
}

// TestFavicon covers the icon at its fixed path. It is the embedded SVG
// icon. A browser keeps it for a day.
func TestFavicon(t *testing.T) {
	t.Parallel()

	app := fiber.New()
	app.Get("/favicon.ico", Favicon)

	response, err := app.Test(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/favicon.ico", http.NoBody))
	require.NoError(t, err)

	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, response.StatusCode)
	assert.Equal(t, "image/svg+xml", response.Header.Get("Content-Type"))
	assert.Equal(t, faviconCacheControl, response.Header.Get("Cache-Control"))
	assert.Contains(t, string(body), "<svg")
}
