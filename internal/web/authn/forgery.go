// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"errors"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/csrf"

	"github.com/nicholas-fedor/gpsu/internal/web/browser"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// refusedLead opens the page's message of every refused form. The rest of
// the message says how to fix the problem.
const refusedLead = "gpsu didn't accept the form. "

// refuseForgery explains a change the CSRF check refused. A browser shows
// its page. That page says why and how to try again. A script reads what
// was missing or wrong. A refusal for anything but an expired page is logged
// at debug level. Anyone can send one, so a louder level would let them
// fill the log. The check's other failures pass on as they are. They come
// from the check's own setup rather than from the request.
//
// Parameters:
//   - c: the request.
//   - err: why the check refused.
//
// Returns:
//   - error: a [browser.Error] with status 403, or the check's own failure.
func (s *Authn) refuseForgery(c fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, csrf.ErrTokenNotFound), errors.Is(err, csrf.ErrTokenInvalid):
		return browser.Refuse(fiber.StatusForbidden,
			"the CSRF token is missing or expired. Send the session's token in the "+csrfHeader+" header",
			layout.NoticePage{
				Title: "This page expired", Message: refusedLead + "Reload the page and try again.",
				Link: "", LinkLabel: "Reload the page",
			})
	case errors.Is(err, csrf.ErrRefererNotFound):
		s.deps.Log.Debug(c.Context(), "Form refused without its origin", keyAddress, c.IP(), keyError, err)

		return browser.Refuse(fiber.StatusForbidden,
			"the request names no origin. Send an Origin or Referer header of "+s.origin,
			layout.NoticePage{
				Title: "This form didn't say where it came from",
				Message: refusedLead + "A browser setting or a proxy hid the page it came from. " +
					"Ask your admin to check the proxy's Referrer-Policy.",
				Link: s.origin + browser.Home, LinkLabel: "Open gpsu",
			})
	case errors.Is(err, csrf.ErrOriginNoMatch), errors.Is(err, csrf.ErrOriginInvalid),
		errors.Is(err, csrf.ErrRefererNoMatch), errors.Is(err, csrf.ErrRefererInvalid):
		s.deps.Log.Debug(c.Context(), "Form refused from another origin", keyAddress, c.IP(), keyError, err)

		return browser.Refuse(fiber.StatusForbidden, "the request's origin isn't "+s.origin,
			layout.NoticePage{
				Title:   "This form came from another address",
				Message: refusedLead + "Open gpsu at " + s.origin + " and try again.",
				Link:    s.origin + browser.Home, LinkLabel: "Open gpsu",
			})
	case errors.Is(err, csrf.ErrFetchSiteInvalid):
		s.deps.Log.Debug(c.Context(), "Form refused for its Sec-Fetch-Site header", keyAddress, c.IP(), keyError, err)

		return browser.Refuse(fiber.StatusForbidden, "the request's Sec-Fetch-Site header isn't valid",
			layout.NoticePage{
				Title: "Your browser sent a header gpsu can't check",
				Message: refusedLead + "Reload the page and try again. " +
					"If it keeps happening, try another browser.",
				Link: "", LinkLabel: "Reload the page",
			})
	default:
		return err
	}
}
