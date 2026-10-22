// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package assets

import (
	"github.com/gofiber/fiber/v3"
)

// assetCacheControl lets browsers keep an embedded file for good, since its
// name changes with its contents.
const assetCacheControl = "public, max-age=31536000, immutable"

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

	c.Set(fiber.HeaderContentType, asset.ContentType)
	c.Set(fiber.HeaderCacheControl, assetCacheControl)

	return c.Send(asset.Body)
}
