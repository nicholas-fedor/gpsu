// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package browser

import (
	"errors"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// TestRefusal covers a refusal's two sets of words. A script reads its
// message, and code that reads a *fiber.Error finds its status. A browser
// gets its own page, however deep the refusal is wrapped.
func TestRefusal(t *testing.T) {
	t.Parallel()

	page := layout.NoticePage{
		Title: "Your account has no access", Message: "Ask an admin for access.",
		Link: "/auth/login", LinkLabel: "Go to sign in",
	}
	refused := Refuse(fiber.StatusForbidden, "no access for this user", page)

	assert.Equal(t, "no access for this user", refused.Error())

	var httpErr *fiber.Error
	require.ErrorAs(t, refused, &httpErr)
	assert.Equal(t, fiber.NewError(fiber.StatusForbidden, "no access for this user"), httpErr)

	assert.Equal(t, page, PageOf(fiber.StatusForbidden, errors.Join(errors.New("context"), refused)))
}

// TestPageOf covers the page an error without its own page gets. Its status
// code chooses the words. A missing page and a refusal lead to the front
// page. Anything else leads back to the page the request came from.
func TestPageOf(t *testing.T) {
	t.Parallel()

	for status, want := range map[int]layout.NoticePage{
		fiber.StatusForbidden: {
			Title:   "You don't have access to this page",
			Message: "Your role doesn't allow it. Ask an admin if you need access.",
			Link:    Home, LinkLabel: "Go to the overview",
		},
		fiber.StatusNotFound: {
			Title:   "This page doesn't exist",
			Message: "It may have been removed. Check the address, or go to the overview.",
			Link:    Home, LinkLabel: "Go to the overview",
		},
		fiber.StatusBadGateway: {
			Title: "Something went wrong",
			Message: "gpsu couldn't finish the request. Try again. " +
				"If it keeps happening, an admin can find the cause in gpsu's log.",
			Link: "", LinkLabel: "Try again",
		},
		fiber.StatusBadRequest: {
			Title: "gpsu didn't accept the request", Message: "Go back and try again.",
			Link: "", LinkLabel: "Try again",
		},
	} {
		assert.Equal(t, want, PageOf(status, fiber.NewError(status)), "%+v", status)
	}
}
