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

	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// documentAccept is the Accept header of a browser's page load or form
// submission (Fetch Standard, §2.2.2 "Headers").
const documentAccept = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"

// TestRequestKinds covers telling a browser's requests apart. htmx marks its
// own. A page load and a form's submission prefer HTML. A script's fetch
// accepts any type, so it gets no page. Neither does a script that ranks
// HTML below JSON or refuses it.
func TestRequestKinds(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		header http.Header
		htmx   bool
		page   bool
	}{
		"page load": {header: http.Header{"Accept": {documentAccept}}, htmx: false, page: true},
		"htmx":      {header: http.Header{"Hx-Request": {"true"}, "Accept": {"text/html"}}, htmx: true, page: true},
		"fetch":     {header: http.Header{"Accept": {"*/*"}}, htmx: false, page: false},
		"script":    {header: http.Header{"Accept": {"application/json"}}, htmx: false, page: false},
		"no accept": {header: nil, htmx: false, page: false},
		"json first": {
			header: http.Header{"Accept": {"application/json, text/html;q=0.1"}}, htmx: false, page: false,
		},
		"html refused": {header: http.Header{"Accept": {"text/html;q=0, */*"}}, htmx: false, page: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var htmx, page bool

			serve(t, http.MethodGet, "/", test.header, func(c fiber.Ctx) error {
				htmx, page = FromHTMX(c), WantsPage(c)

				return nil
			})
			assert.Equal(t, test.htmx, htmx)
			assert.Equal(t, test.page, page)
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

// TestShowNotice covers a notice page. No cache keeps it. It replaces what
// the handler wrote before. A page without a link leads back to the page the
// request came from. htmx swaps the page in for the whole page. A page load
// gets it as it is.
func TestShowNotice(t *testing.T) {
	t.Parallel()

	page := layout.NoticePage{
		Title: "This page expired", Message: "Reload the page and try again.", Link: "", LinkLabel: "Reload the page",
	}

	for name, test := range map[string]struct {
		header http.Header
		htmx   bool
	}{
		"page load": {header: http.Header{"Referer": {"http://gpsu.example/servers/r730xd"}}, htmx: false},
		"htmx": {
			header: http.Header{"Hx-Request": {"true"}, "Hx-Current-Url": {"http://gpsu.example/servers/r730xd"}},
			htmx:   true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			header, body := serve(t, http.MethodPost, "/servers/r730xd/curve", test.header, func(c fiber.Ctx) error {
				c.Response().AppendBodyString("half a page")

				return ShowNotice(c, fiber.StatusForbidden, page)
			})
			assert.NotContains(t, body, "half a page")
			assert.Equal(t, fiber.MIMETextHTMLCharsetUTF8, header.Get("Content-Type"))
			assert.Equal(t, "no-store", header.Get("Cache-Control"))
			assert.Contains(t, body, "<title>This page expired · gpsu</title>")
			assert.Contains(t, body, `href="/servers/r730xd"`)

			if test.htmx {
				assert.Equal(t, "body", header.Get("Hx-Retarget"))
				assert.Equal(t, "outerHTML", header.Get("Hx-Reswap"))
			} else {
				assert.Empty(t, header.Get("Hx-Retarget"))
			}
		})
	}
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
