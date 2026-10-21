// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package auth signs users in with OpenID Connect and decides what they may
// do.
//
// A browser signs in with the authorization code flow and PKCE (RFC 7636)
// through the web client: [Authenticator.Begin] builds the authorization URL
// with a random state, nonce, and code verifier, and [Authenticator.Finish]
// checks the state, exchanges the code, verifies the ID token and its nonce,
// and returns the [Principal]. The web layer keeps the principal in a
// server-side session.
//
// A command-line client signs in with the device authorization grant (RFC
// 8628) through its own public client and sends its access token as a bearer
// token. [Authenticator.Bearer] verifies the token against the issuer it
// names, and accepts it only when its audience or authorized party is one of
// the configured command-line clients. Tokens of the web client are never
// accepted as bearer tokens, since the web client's tokens stay on the
// server.
//
// Roles come from the token's groups claim, mapped by configuration. A user in
// no mapped group is refused. Roles are taken at sign-in, so a change of
// groups takes effect at the next sign-in or token.
//
// Discovery runs on first use rather than at startup, and a failure is
// retried on a later request, so an identity provider that starts after gpsu
// never holds up fan control. Until discovery succeeds, sign-in fails with
// [ErrUnavailable].
package auth
