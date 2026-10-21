// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package auth signs users in with OpenID Connect and decides what they may
// do.
//
// A browser signs in with the authorization code flow and PKCE (RFC 7636)
// through the web client: [Authenticator.Begin] builds the authorization URL
// with a random state, nonce, and code verifier, and [Authenticator.Finish]
// checks the state, exchanges the code, verifies the ID token and its nonce,
// and returns the user's [Identity].
//
// A command-line client signs in with the device authorization grant (RFC
// 8628) through its own public client and sends its access token as a bearer
// token. [Authenticator.Bearer] verifies the token against the issuer it
// names, and accepts it only when its audience or authorized party is one of
// the configured command-line clients. Tokens of the web client are never
// accepted as bearer tokens, since the web client's tokens stay on the
// server.
//
// Authentication here only proves who the user is: [Identity] carries the
// role the user's groups map to, which gpsu uses as the user's starting role.
// Whether the user may do anything, and what, is decided by the user's record
// in gpsu on every request.
//
// Discovery runs on first use rather than at startup, and a failure is
// retried on a later request, so an identity provider that starts after gpsu
// never holds up fan control. Until discovery succeeds, sign-in fails with
// [ErrUnavailable].
package auth
