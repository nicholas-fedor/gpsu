// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package frame

import (
	"slices"

	"github.com/gofiber/fiber/v3"
)

// Router registers a page's routes behind the handlers that sign a browser
// in.
type Router struct {
	// router is where the routes go.
	router fiber.Router

	// guards run before each route's handler.
	guards []any
}

// NewRouter returns a router.
//
// Parameters:
//   - router: where the routes go.
//   - guards: the session, CSRF, and sign-in handlers, in order.
//
// Returns:
//   - Router: the router.
func NewRouter(router fiber.Router, guards ...any) Router {
	return Router{router: router, guards: guards}
}

// Get registers a GET route.
//
// Parameters:
//   - path: the route's path.
//   - handler: its handler.
func (r Router) Get(path string, handler fiber.Handler) {
	chain := r.chain(handler)
	r.router.Get(path, chain[0], chain[1:]...)
}

// Post registers a POST route.
//
// Parameters:
//   - path: the route's path.
//   - handler: its handler.
func (r Router) Post(path string, handler fiber.Handler) {
	chain := r.chain(handler)
	r.router.Post(path, chain[0], chain[1:]...)
}

// With returns a router whose routes also pass more guards. A role check is one
// example.
//
// Parameters:
//   - guards: the guards, run after the router's own.
//
// Returns:
//   - Router: the router.
func (r Router) With(guards ...any) Router {
	return Router{router: r.router, guards: append(slices.Clone(r.guards), guards...)}
}

// chain returns the guards followed by a handler.
//
// Parameters:
//   - handler: the handler.
//
// Returns:
//   - []any: the handlers in order.
func (r Router) chain(handler fiber.Handler) []any {
	return append(slices.Clone(r.guards), handler)
}
