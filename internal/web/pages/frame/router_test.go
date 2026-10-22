// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package frame

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRouter covers routes behind guards. A guard that passes reaches the
// handler for both methods. A guard that refuses stops the request.
func TestRouter(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		guard fiber.Handler
		want  int
	}{
		"passes":  {func(c fiber.Ctx) error { return c.Next() }, http.StatusTeapot},
		"refuses": {func(fiber.Ctx) error { return fiber.ErrUnauthorized }, http.StatusUnauthorized},
	} {
		app := fiber.New()
		routes := NewRouter(app, test.guard)
		routes.Get("/page", func(c fiber.Ctx) error { return c.SendStatus(http.StatusTeapot) })
		routes.Post("/page", func(c fiber.Ctx) error { return c.SendStatus(http.StatusTeapot) })

		for _, method := range []string{http.MethodGet, http.MethodPost} {
			response, err := app.Test(httptest.NewRequestWithContext(t.Context(), method, "/page", http.NoBody))
			require.NoError(t, err)
			require.NoError(t, response.Body.Close())
			assert.Equal(t, test.want, response.StatusCode, "%s %s", name, method)
		}
	}
}

// TestRouterWith covers more guards for some routes. They run after the
// router's own, and the routes registered without them are not affected.
func TestRouterWith(t *testing.T) {
	t.Parallel()

	app := fiber.New()
	routes := NewRouter(app, func(c fiber.Ctx) error { return c.Next() })
	routes.Get("/open", func(c fiber.Ctx) error { return c.SendStatus(http.StatusTeapot) })
	routes.With(func(fiber.Ctx) error { return fiber.ErrForbidden }).
		Get("/admin", func(c fiber.Ctx) error { return c.SendStatus(http.StatusTeapot) })

	for target, want := range map[string]int{"/open": http.StatusTeapot, "/admin": http.StatusForbidden} {
		response, err := app.Test(httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody))
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
		assert.Equal(t, want, response.StatusCode, target)
	}
}
