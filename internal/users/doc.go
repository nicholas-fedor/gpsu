// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package users decides who may use gpsu and what they may do.
//
// The identity provider proves who someone is. gpsu records each user on their
// first browser sign-in. It gives them the role their groups map to. An admin
// may then set a different role in gpsu. That role wins. An admin may also
// disable the user. Every request is decided here from the user's record as it
// is at that moment. A changed role, a disabled user, or a sign-out therefore
// takes effect on the very next request. That holds for a browser session, a
// command-line token, and a personal API token alike.
//
// A user is created only by a browser sign-in. A command-line token for a
// subject gpsu has not seen is refused rather than creating a second record.
// Two identity providers that disagree about a user's subject then fail
// visibly instead of splitting one person in two.
//
// Personal API tokens act with their owner's current role. Their secrets are
// shown once and kept only as SHA-256 hashes. A secret of 128 random bits
// needs no slow hash.
package users
