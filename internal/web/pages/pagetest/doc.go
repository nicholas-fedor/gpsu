// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package pagetest serves a page in tests.
//
// A Harness stands in for the web server's sign-in. It signs every request in
// as one caller. It mocks what the frame reads and keeps the live state of one
// server named r730xd.
package pagetest
