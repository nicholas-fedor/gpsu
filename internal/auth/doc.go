// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package auth signs users in with OpenID Connect and decides what they may
// do.
//
// A browser signs in with the authorization code flow and PKCE (RFC 7636)
// through the web client. [Authenticator.Begin] builds the authorization URL
// with a random state, nonce, and code verifier. [Authenticator.Finish]
// checks the state and exchanges the code. It then verifies the ID token and
// its nonce and returns the user's [Identity].
//
// A command-line client signs in with the device authorization grant (RFC
// 8628) through its own public client and sends its access token as a bearer
// token. [Authenticator.Bearer] verifies the token against the issuer it
// names. It accepts the token only when its audience or authorized party is
// one of the configured command-line clients. Tokens of the web client are
// never accepted as bearer tokens, since the web client's tokens stay on the
// server.
//
// Authentication here only proves who the user is. [Identity] carries the
// role the user's groups map to, and that role becomes the user's starting
// role in gpsu. On every request, the user's record in gpsu decides whether
// the user may do anything and what they may do.
//
// Discovery runs on first use rather than at startup. A failure is retried on
// a later request. An identity provider that starts after gpsu therefore
// never holds up fan control. Until discovery succeeds, sign-in fails with
// [ErrUnavailable].
package auth
