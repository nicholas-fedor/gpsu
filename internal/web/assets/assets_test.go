// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package assets

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAssets covers the embedded files. Each is served with its media type
// under a name with a hash of its contents. An unknown one is never served.
func TestAssets(t *testing.T) {
	t.Parallel()

	for name, contentType := range map[string]string{
		"app.css":       "text/css; charset=utf-8",
		"htmx.min.js":   "text/javascript; charset=utf-8",
		"hx-sse.min.js": "text/javascript; charset=utf-8",
		"favicon.svg":   "image/svg+xml",
	} {
		served := Path(name)
		assert.Regexp(t, `^/static/[a-z.-]+\.[0-9a-f]{12}\.[a-z0-9]+$`, served, name)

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
