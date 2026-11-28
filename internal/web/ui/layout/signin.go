// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package layout

import "net/url"

// SignInPage is the sign-in page of local accounts.
type SignInPage struct {
	// Error explains a refused sign-in, or is "".
	Error string

	// Wait says how long a throttled username waits, or is "".
	Wait string

	// Username is the username typed before, or "".
	Username string

	// Next is where the sign-in lands afterwards.
	Next string

	// CSRFToken is the session's token. The form sends it.
	CSRFToken string

	// Provider names the identity provider on its button, or is "" without
	// one.
	Provider string

	// Version is gpsu's version.
	Version string

	// SetupPending reports that gpsu waits for its owner to be set up.
	SetupPending bool

	// Passkeys reports that a passkey can sign in.
	Passkeys bool
}

// SignInPath is the sign-in page's path. Its form posts there too.
const SignInPath = "/auth/login"

// ProviderURL is where the provider's button starts its sign-in.
//
// Returns:
//   - string: the URL, keeping where to land.
func (p *SignInPage) ProviderURL() string {
	return "/auth/oidc?next=" + url.QueryEscape(p.Next)
}
