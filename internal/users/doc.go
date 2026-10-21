// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package users decides who may use gpsu and what they may do.
//
// The identity provider proves who someone is. gpsu records each user on
// their first browser sign-in, with the role their groups map to, and an
// admin may then set a different role in gpsu, which wins, or disable the
// user. Every request is decided here, from the user's record as it is at
// that moment, so a changed role, a disabled user, or a sign-out takes effect
// on the very next request, whether it comes with a browser session, a
// command-line token, or a personal API token.
//
// A user is created only by a browser sign-in. A command-line token for a
// subject gpsu has not seen is refused rather than creating a second record,
// so two identity providers that disagree about a user's subject fail
// visibly instead of splitting one person in two.
//
// Personal API tokens act with their owner's current role. Their secrets are
// shown once and kept only as SHA-256 hashes, since 128 random bits need no
// slow hash.
package users
