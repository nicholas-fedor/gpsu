// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package assets

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/theme"
)

// Themes reads a theme's stylesheet.
type Themes interface {
	// Entry returns a theme with its stylesheet.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - id: the theme.
	//
	// Returns:
	//   - theme.Entry: the theme.
	//   - error: [theme.ErrNotFound], or a failed query.
	Entry(ctx context.Context, id string) (theme.Entry, error)
}

// sheetRevalidate makes a browser check a theme's stylesheet again on each
// use. It applies when a link names no version or an old one.
const sheetRevalidate = "no-cache"

// ThemeSheets returns a handler that serves each theme's stylesheet. A
// request that names the current version may keep it for good. A theme's
// colors are no secret. The handler therefore serves pages before sign-in
// too.
//
// Parameters:
//   - themes: the themes.
//
// Returns:
//   - fiber.Handler: the handler. Its route ends in the parameter "file".
func ThemeSheets(themes Themes) fiber.Handler {
	return func(c fiber.Ctx) error {
		id, found := theme.SheetID(c.Params("file"))
		if !found {
			return fiber.ErrNotFound
		}

		entry, err := themes.Entry(c.Context(), id)
		if errors.Is(err, theme.ErrNotFound) {
			return fiber.ErrNotFound
		}

		if err != nil {
			return fmt.Errorf("read theme: %w", err)
		}

		cache := sheetRevalidate
		if c.Query("v") == entry.Hash {
			cache = assetCacheControl
		}

		c.Set(fiber.HeaderContentType, "text/css; charset=utf-8")
		c.Set(fiber.HeaderCacheControl, cache)

		return c.Send(entry.CSS)
	}
}
