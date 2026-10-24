// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package owner makes sure one admin owns gpsu. The owner signs in with a
// local password. They therefore get in even while the identity provider is
// down.
//
// At startup, gpsu makes its only eligible admin the owner. With none, it
// makes a one-time setup code and prints it in its log. Whoever reads the log
// sets up the owner's account with that code. The code is the one secret gpsu
// logs. It stops working once setup is done. A new one replaces it at each
// start until then.
package owner
