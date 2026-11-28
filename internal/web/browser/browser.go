// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package browser

import (
	"net/url"
	"strings"

	"github.com/gofiber/fiber/v3"
)

// htmx headers.
const (
	// headerHXRequest marks a request htmx made.
	headerHXRequest = "HX-Request"

	// headerHXCurrentURL is the page htmx made the request from.
	headerHXCurrentURL = "HX-Current-URL"

	// headerHXRedirect tells htmx to load another page in place of the
	// current one.
	headerHXRedirect = "HX-Redirect"
)

// Home is the site's front page. A path that leads off the site falls back
// to it.
const Home = "/"

// FromHTMX reports whether htmx made a request.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - bool: true for a request htmx made.
func FromHTMX(c fiber.Ctx) bool {
	return c.Get(headerHXRequest) == "true"
}

// SendTo tells htmx to load another page in place of the current one.
//
// Parameters:
//   - c: the request htmx made.
//   - page: the page to load.
func SendTo(c fiber.Ctx, page string) {
	c.Set(headerHXRedirect, page)
}

// StartPrivatePage starts an HTML response that no cache keeps. A setup
// link's page holds the link's secret in its address. A second factor's page
// holds one-time codes. The site's referrer policy keeps such an address
// from other sites. The page leaves that policy as it is, because the CSRF
// check needs the origin it lets the browser send.
//
// Parameters:
//   - c: the request.
//   - status: the response's status code.
func StartPrivatePage(c fiber.Ctx, status int) {
	c.Status(status)
	c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)
	c.Set(fiber.HeaderCacheControl, "no-store")
}

// CurrentPage returns the path of the page the browser shows the request
// from. htmx names that page in HX-Current-URL. A page load is the page
// itself. A form's submission names its page in Referer. Only the path and
// the query are kept. The result is [Home] when no header names a page.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - string: a path on this site.
func CurrentPage(c fiber.Ctx) string {
	var from string

	switch {
	case FromHTMX(c):
		from = c.Get(headerHXCurrentURL)
	case c.Method() == fiber.MethodGet || c.Method() == fiber.MethodHead:
		from = c.OriginalURL()
	default:
		from = c.Get(fiber.HeaderReferer)
	}

	page, err := url.Parse(from)
	if err != nil || page.Path == "" {
		return Home
	}

	return LocalPath(page.RequestURI())
}

// LocalPath returns a path when it leads to a page on this site. Otherwise
// it returns [Home]. A link or a redirect built from it never leads to
// another site. A path that starts with one slash names no scheme and no
// host, so it can't lead elsewhere.
//
// Parameters:
//   - path: the path and query, such as a sign-in's next page.
//
// Returns:
//   - string: a path on this site.
func LocalPath(path string) string {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\\\r\n\t") {
		return Home
	}

	_, err := url.Parse(path)
	if err != nil {
		return Home
	}

	return path
}
