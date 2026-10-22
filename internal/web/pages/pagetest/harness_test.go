// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package pagetest

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
)

// TestHarness covers a page served through the harness. Every request comes
// from the harness's caller. Gets and posted forms both reach the page.
func TestHarness(t *testing.T) {
	t.Parallel()

	h := New(t, auth.RoleOperator)
	routes := h.Router()
	routes.Get("/who", func(c fiber.Ctx) error { return c.SendString(authz.CallerOf(c).User.Name) })
	routes.Post("/echo", func(c fiber.Ctx) error { return c.SendString(c.FormValue("say")) })

	reply := h.Get(t, "/who")
	assert.Equal(t, http.StatusOK, reply.Status)
	assert.Equal(t, "Sam", reply.Body)

	reply = h.Post(t, "/echo", url.Values{"say": {"hello"}})
	assert.Equal(t, "hello", reply.Body)

	assert.Equal(t, Server, Config().Name)
	assert.Contains(t, h.Configs, Server)
	assert.Len(t, h.Hub.Servers(), 1)
}
