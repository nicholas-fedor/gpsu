// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package authn finds who makes each request and signs browsers in and out.
//
// A browser signs in with the identity provider and keeps a session cookie
// that names only its login. A revoked login or a disabled user then takes
// effect on the very next request. A script sends a bearer token instead.
// That is a command-line client's access token or a personal API token. A
// request with one never falls back to the session. Browser changes need the
// session's CSRF token. Package authz then decides what the caller may do.
package authn
