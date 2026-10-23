// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package accounts signs users in to local accounts with a username and a
// password. It needs no identity provider.
//
// Each account's subject is its username after [auth.LocalPrefix]. Local
// accounts therefore share the users' records, logins, roles, and tokens
// with users from the identity provider.
//
// Sign-in resists guessing in three ways:
//   - A username that keeps failing waits longer before each attempt. Unknown
//     usernames wait the same way. The wait therefore reveals nothing.
//   - An unknown username is checked against a stand-in hash. It then takes
//     as long as a known one.
//   - Only a few hashes are computed at once. Each one needs 64 MiB.
package accounts
