// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package assets

import (
	"github.com/gofiber/fiber/v3"
)

// Cache lifetimes.
const (
	// assetCacheControl lets browsers keep an embedded file for good. Its
	// name changes with its contents.
	assetCacheControl = "public, max-age=31536000, immutable"

	// faviconCacheControl lets browsers keep the icon at its fixed path for a
	// day.
	faviconCacheControl = "public, max-age=86400"
)

// Serve serves an embedded file by its hashed path.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a path no file is served at.
func Serve(c fiber.Ctx) error {
	asset, ok := Lookup(c.Path())
	if !ok {
		return fiber.ErrNotFound
	}

	return asset.send(c, assetCacheControl)
}

// Favicon serves gpsu's icon at /favicon.ico. A browser asks for it there on a
// page that names no icon, such as an error. The icon is an SVG. Browsers
// read it by its media type, not by the path's extension.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failure to write.
func Favicon(c fiber.Ctx) error {
	asset, ok := Lookup(Path("favicon.svg"))
	if !ok {
		return fiber.ErrNotFound
	}

	return asset.send(c, faviconCacheControl)
}

// send answers a request with the file. It sends the gzipped contents to a
// client that asks for them.
//
// Parameters:
//   - c: the request.
//   - cacheControl: how long a browser may keep the file.
//
// Returns:
//   - error: a failure to write.
func (a Asset) send(c fiber.Ctx, cacheControl string) error {
	c.Set(fiber.HeaderContentType, a.ContentType)
	c.Set(fiber.HeaderCacheControl, cacheControl)

	if a.Gzipped == nil {
		return c.Send(a.Body)
	}

	c.Vary(fiber.HeaderAcceptEncoding)

	// A request without Accept-Encoding takes the first offer (RFC 9110,
	// section 12.5.3). Its client may not decompress, so that is identity.
	if c.AcceptsEncodings(fiber.StrIdentity, fiber.StrGzip) != fiber.StrGzip {
		return c.Send(a.Body)
	}

	c.Set(fiber.HeaderContentEncoding, fiber.StrGzip)

	return c.Send(a.Gzipped)
}
