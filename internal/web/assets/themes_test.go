// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package assets

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/theme"
	"github.com/nicholas-fedor/gpsu/internal/web/assets/mocks"
)

// TestThemeSheets covers serving a theme's stylesheet. A link that names the
// current version may be kept for good. One that names an old version is
// checked again. A theme that does not exist and a name that is not a
// stylesheet are refused. A failed read is an error.
func TestThemeSheets(t *testing.T) {
	t.Parallel()

	themes := mocks.NewMockThemes(t)
	themes.EXPECT().Entry(mock.Anything, "dracula").Return(theme.Entry{
		Resolved: theme.Resolved{}, Theme: theme.Theme{}, Hash: "abc", CSS: []byte(":root {}\n"),
	}, nil)
	themes.EXPECT().Entry(mock.Anything, "gone").Return(theme.Entry{}, theme.ErrNotFound)
	themes.EXPECT().Entry(mock.Anything, "broken").Return(theme.Entry{}, errors.New("database gone"))

	app := fiber.New()
	app.Get(theme.SheetPrefix+":file", ThemeSheets(themes))

	get := func(target string) (int, http.Header, string) {
		response, err := app.Test(httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody))
		require.NoError(t, err)

		defer response.Body.Close()

		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)

		return response.StatusCode, response.Header, string(body)
	}

	code, header, body := get("/themes/dracula.css?v=abc")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "text/css; charset=utf-8", header.Get("Content-Type"))
	assert.Equal(t, assetCacheControl, header.Get("Cache-Control"))
	assert.Equal(t, ":root {}\n", body)

	_, header, _ = get("/themes/dracula.css?v=old")
	assert.Equal(t, sheetRevalidate, header.Get("Cache-Control"))

	code, _, _ = get("/themes/gone.css")
	assert.Equal(t, http.StatusNotFound, code)

	code, _, _ = get("/themes/dracula.js")
	assert.Equal(t, http.StatusNotFound, code)

	code, _, _ = get("/themes/broken.css")
	assert.Equal(t, http.StatusInternalServerError, code)
}
