// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package authtest runs an OpenID Connect provider in a test. It serves
// discovery, signing keys, and a token endpoint that checks PKCE (RFC 7636
// §4.6). It signs RS256 tokens with a key generated for the test.
package authtest
