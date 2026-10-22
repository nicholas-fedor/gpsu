// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package credentials keeps the command line's sign-in to a gpsu server.
//
// A device sign-in leaves an access token and a refresh token. They live in
// a file only the user may read, under the XDG state directory. Before an
// access token expires, the refresh token gets a new one. A provider that
// rotates refresh tokens hands out a new one each time, and each is saved.
package credentials
