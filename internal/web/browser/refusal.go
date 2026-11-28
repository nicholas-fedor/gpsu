// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package browser

import (
	"errors"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// Error is a refused request with words for each kind of client. A script
// reads its status and message. A browser shows its page.
type Error struct {
	// http is the status and the message a script reads.
	http *fiber.Error

	// Page is what a browser shows. A page without a link leads back to the
	// page the request came from.
	Page layout.NoticePage
}

// Words of the buttons on the pages [PageOf] chooses.
const (
	// overviewLabel leads to the front page.
	overviewLabel = "Go to the overview"

	// retryLabel leads back to the page the request came from.
	retryLabel = "Try again"
)

// Refuse returns a refusal.
//
// Parameters:
//   - status: the response's status code.
//   - message: what a script reads, such as "no access for this user".
//   - page: what a browser shows.
//
// Returns:
//   - *Error: the refusal.
func Refuse(status int, message string, page layout.NoticePage) *Error {
	return &Error{Page: page, http: fiber.NewError(status, message)}
}

// PageOf returns the page a browser shows for a failed request. An [Error]
// brings its own page. Any other error gets a page chosen by its status
// code.
//
// Parameters:
//   - status: the response's status code.
//   - err: why the request failed.
//
// Returns:
//   - layout.NoticePage: the page.
func PageOf(status int, err error) layout.NoticePage {
	if refused, ok := errors.AsType[*Error](err); ok {
		return refused.Page
	}

	switch {
	case status == fiber.StatusForbidden:
		return layout.NoticePage{
			Title:   "You don't have access to this page",
			Message: "Your role doesn't allow it. Ask an admin if you need access.",
			Link:    Home, LinkLabel: overviewLabel,
		}
	case status == fiber.StatusNotFound:
		return layout.NoticePage{
			Title:   "This page doesn't exist",
			Message: "It may have been removed. Check the address, or go to the overview.",
			Link:    Home, LinkLabel: overviewLabel,
		}
	case status >= fiber.StatusInternalServerError:
		return layout.NoticePage{
			Title: "Something went wrong",
			Message: "gpsu couldn't finish the request. Try again. " +
				"If it keeps happening, an admin can find the cause in gpsu's log.",
			Link: "", LinkLabel: retryLabel,
		}
	default:
		return layout.NoticePage{
			Title: "gpsu didn't accept the request", Message: "Go back and try again.",
			Link: "", LinkLabel: retryLabel,
		}
	}
}

// Error returns the message a script reads.
//
// Returns:
//   - string: the message.
func (e *Error) Error() string {
	return e.http.Message
}

// Unwrap returns the refusal's HTTP error. Code that reads a [*fiber.Error]
// therefore finds its status and message.
//
// Returns:
//   - error: the HTTP error.
func (e *Error) Unwrap() error {
	return e.http
}
