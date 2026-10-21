// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package web serves gpsu's JSON API, its live event stream, and browser
// sign-in, behind OpenID Connect.
//
// Every route under /api/v1 needs a signed-in user. A request with an
// Authorization header is judged by its bearer token alone, and is never
// let through on a session cookie when the token fails. Without the header,
// the request needs a session from browser sign-in, and a request that
// changes something also needs its CSRF token. Viewers may read status,
// history, and the event stream. Admins may also read the audit log.
//
// Nothing here can hold up a controller. [Live] keeps each server's latest
// sample in memory, and gives each event stream a buffered channel that drops
// samples a slow client has not taken. A panic in a handler is recovered and
// answered with a 500, so it never stops the daemon.
package web
