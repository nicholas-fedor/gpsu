// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package authtest runs an OpenID Connect provider in a test. It serves
// discovery and its signing keys. Its token endpoint checks PKCE (RFC 7636
// §4.6). It also runs device sign-ins (RFC 8628) and rotates refresh
// tokens. It signs RS256 tokens with a key generated for the test.
package authtest
