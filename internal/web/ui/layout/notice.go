// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package layout

// NoticePage is a page without the sidebar that has one thing to say. It
// says what happened and offers one way on.
type NoticePage struct {
	// Title says what happened.
	Title string

	// Message says what it means for the user and what to do.
	Message string

	// Link is where the page's button leads.
	Link string

	// LinkLabel is the button's text.
	LinkLabel string
}

// SignedOutPage returns what the page after signing out says. It offers a
// way back in.
//
// Returns:
//   - NoticePage: the page.
func SignedOutPage() NoticePage {
	return NoticePage{
		Title: "Signed out", Message: "You have signed out of gpsu.", Link: SignInPath, LinkLabel: "Sign in again",
	}
}
