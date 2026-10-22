// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// assetCacheControl lets browsers keep an embedded file for good, since its
// name changes with its contents.
const assetCacheControl = "public, max-age=31536000, immutable"

// staticAsset serves an embedded file by its hashed path.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a path no file is served at.
func staticAsset(c fiber.Ctx) error {
	asset, ok := ui.LookupAsset(c.Path())
	if !ok {
		return fiber.ErrNotFound
	}

	c.Set(fiber.HeaderContentType, asset.ContentType)
	c.Set(fiber.HeaderCacheControl, assetCacheControl)

	return c.Send(asset.Body)
}
