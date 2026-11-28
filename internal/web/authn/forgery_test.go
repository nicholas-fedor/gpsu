// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"errors"
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/csrf"
	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/browser"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// TestRefuseForgery covers how each refusal of the CSRF check is explained.
// Every refusal is a 403. A script reads what was missing or wrong. A
// browser's page says what to do and links there. An expired page leads
// back to the page the form came from. An origin problem links to gpsu at
// its public URL.
func TestRefuseForgery(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		err     error
		message string
		page    layout.NoticePage
	}{
		"expired page": {
			err:     csrf.ErrTokenNotFound,
			message: "the CSRF token is missing or expired. Send the session's token in the X-Csrf-Token header",
			page: layout.NoticePage{
				Title: "This page expired", Message: "gpsu didn't accept the form. Reload the page and try again.",
				Link: "", LinkLabel: "Reload the page",
			},
		},
		"hidden origin": {
			err:     csrf.ErrRefererNotFound,
			message: "the request names no origin. Send an Origin or Referer header of http://gpsu.example",
			page: layout.NoticePage{
				Title: "This form didn't say where it came from",
				Message: "gpsu didn't accept the form. A browser setting or a proxy hid the page it came from. " +
					"Ask your admin to check the proxy's Referrer-Policy.",
				Link: "http://gpsu.example/", LinkLabel: "Open gpsu",
			},
		},
		"invalid Sec-Fetch-Site": {
			err:     csrf.ErrFetchSiteInvalid,
			message: "the request's Sec-Fetch-Site header isn't valid",
			page: layout.NoticePage{
				Title: "Your browser sent a header gpsu can't check",
				Message: "gpsu didn't accept the form. Reload the page and try again. " +
					"If it keeps happening, try another browser.",
				Link: "", LinkLabel: "Reload the page",
			},
		},
		"another origin": {
			err:     csrf.ErrOriginNoMatch,
			message: "the request's origin isn't http://gpsu.example",
			page: layout.NoticePage{
				Title:   "This form came from another address",
				Message: "gpsu didn't accept the form. Open gpsu at http://gpsu.example and try again.",
				Link:    "http://gpsu.example/", LinkLabel: "Open gpsu",
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fix := newFixture(t)
			refused := explain(t, http.MethodPost, func(c fiber.Ctx) error { return fix.authn.refuseForgery(c, test.err) })
			assert.Equal(t, browser.Refuse(fiber.StatusForbidden, test.message, test.page), refused)
		})
	}
}

// TestRefuseForgeryPassesOn covers a failure of the CSRF check that isn't a
// refusal of the request. It passes on unchanged.
func TestRefuseForgeryPassesOn(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	failed := errors.New("storage failed")
	assert.Same(t, failed, explain(t, http.MethodPost, func(c fiber.Ctx) error { return fix.authn.refuseForgery(c, failed) }))
}
