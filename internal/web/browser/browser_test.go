// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package browser

import (
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFromHTMX covers telling htmx's requests apart from a browser's own.
func TestFromHTMX(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		header http.Header
		want   bool
	}{
		"htmx":      {header: http.Header{"Hx-Request": {"true"}}, want: true},
		"page load": {header: http.Header{"Accept": {"text/html"}}, want: false},
		"no header": {header: nil, want: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var htmx bool

			serve(t, http.MethodGet, "/", test.header, func(c fiber.Ctx) error {
				htmx = FromHTMX(c)

				return nil
			})
			assert.Equal(t, test.want, htmx)
		})
	}
}

// TestSendTo covers telling htmx to load another page.
func TestSendTo(t *testing.T) {
	t.Parallel()

	header, _ := serve(t, http.MethodGet, "/", nil, func(c fiber.Ctx) error {
		SendTo(c, "/auth/login")

		return nil
	})
	assert.Equal(t, "/auth/login", header.Get("Hx-Redirect"))
}

// TestStartPrivatePage covers starting an HTML page that no cache keeps.
func TestStartPrivatePage(t *testing.T) {
	t.Parallel()

	header, _ := serve(t, http.MethodGet, "/", nil, func(c fiber.Ctx) error {
		StartPrivatePage(c, fiber.StatusGone)

		return nil
	})
	assert.Equal(t, fiber.MIMETextHTMLCharsetUTF8, header.Get("Content-Type"))
	assert.Equal(t, "no-store", header.Get("Cache-Control"))
}

// TestCurrentPage covers finding the page a request came from. htmx names
// it. A page load is the page itself. A form names it in Referer. Only the
// path and query are kept, so the result never leads off the site. Without
// a page, the result is the front page.
func TestCurrentPage(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		header http.Header
		method string
		target string
		want   string
	}{
		"htmx": {
			header: http.Header{"Hx-Request": {"true"}, "Hx-Current-Url": {"http://gpsu.example/servers/r730xd?tab=1"}},
			method: http.MethodPost, target: "/servers/r730xd/curve", want: "/servers/r730xd?tab=1",
		},
		"page load": {header: nil, method: http.MethodGet, target: "/settings?x=1", want: "/settings?x=1"},
		"form": {
			header: http.Header{"Referer": {"http://gpsu.example/auth/setup"}},
			method: http.MethodPost, target: "/auth/setup", want: "/auth/setup",
		},
		"another site": {
			header: http.Header{"Referer": {"https://elsewhere.example/servers"}},
			method: http.MethodPost, target: "/x", want: "/servers",
		},
		"two slashes": {
			header: http.Header{"Referer": {"https://x//elsewhere.example/a"}},
			method: http.MethodPost, target: "/x", want: Home,
		},
		"no page": {header: nil, method: http.MethodPost, target: "/x", want: Home},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var page string

			serve(t, test.method, test.target, test.header, func(c fiber.Ctx) error {
				page = CurrentPage(c)

				return nil
			})
			assert.Equal(t, test.want, page)
		})
	}
}

// TestLocalPath covers the paths a link or a redirect may lead to. Each one
// leads to a page on this site.
func TestLocalPath(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "/x?y=1", LocalPath("/x?y=1"))

	for _, path := range []string{"", "x", "//x", "/\\x", "https://x", "/x\r\nLocation: y", "/%zz"} {
		assert.Equal(t, Home, LocalPath(path), "%q", path)
	}
}

// serve sends one request to a handler.
//
// Parameters:
//   - t: the test.
//   - method: the request's method.
//   - target: the path and query.
//   - header: the request's headers, or nil.
//   - handle: reads or answers the request. A handler that writes nothing
//     answers with no content.
//
// Returns:
//   - http.Header: the response's headers.
//   - string: the response's body.
func serve(
	t *testing.T, method, target string, header http.Header, handle func(fiber.Ctx) error,
) (http.Header, string) {
	t.Helper()

	path, _, _ := strings.Cut(target, "?")

	app := fiber.New()
	app.Add([]string{method}, path, func(c fiber.Ctx) error {
		err := handle(c)
		if err == nil && len(c.Response().Body()) == 0 {
			return c.SendStatus(fiber.StatusNoContent)
		}

		return err
	})

	request := httptest.NewRequestWithContext(t.Context(), method, "http://gpsu.example"+target, http.NoBody)
	maps.Copy(request.Header, header)

	response, err := app.Test(request, fiber.TestConfig{Timeout: 10 * time.Second})
	require.NoError(t, err)

	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	return response.Header, string(body)
}
