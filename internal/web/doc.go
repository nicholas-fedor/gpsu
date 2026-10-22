// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package web serves gpsu's JSON API, its live event stream, and browser
// sign-in. All of them sit behind OpenID Connect.
//
// Every route under /api/v1 needs a signed-in user. A request with an
// Authorization header is judged by its bearer token alone. That token is a
// personal API token or a command-line client's access token. When the token
// fails, the request is never let through on a session cookie. Without the
// header, the request needs a session from browser sign-in. A request that
// changes something also needs its CSRF token. The users package decides who
// the user is and what they may do on every request. A change to a user
// therefore applies at once. Their event streams are ended so they reconnect
// under the change.
//
// Viewers may read status, history, and the event stream. Operators may also
// override fans. Admins may also manage users and read the audit log. Every
// user may see and end their own logins and manage their own personal API
// tokens. A personal API token may not create tokens or change users.
//
// Nothing here can hold up a controller. [Live] keeps each server's latest
// sample in memory. It gives each event stream a buffered channel that drops
// samples a slow client has not taken. A panic in a handler is recovered and
// answered with a 500, so it never stops the daemon.
package web
