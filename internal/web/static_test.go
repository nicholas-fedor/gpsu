// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// TestStaticAssets covers the embedded files: served without signing in,
// with their media type and a cache that keeps them for good, and a path no
// file has refused.
func TestStaticAssets(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	response, body := fix.do(t, http.MethodGet, ui.AssetPath("app.css"), nil)
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.Equal(t, "text/css; charset=utf-8", response.Header.Get("Content-Type"))
	assert.Equal(t, assetCacheControl, response.Header.Get("Cache-Control"))
	assert.NotEmpty(t, body)

	response, _ = fix.do(t, http.MethodGet, "/static/app.css", nil)
	assert.Equal(t, http.StatusNotFound, response.StatusCode)
}
