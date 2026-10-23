// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package secret holds credentials such as BMC passwords. It keeps them out
// of logs, formatted output, and JSON.
//
// A [Secret] is a value held in memory. A [File] is read again at each use.
// A credential rotated by a secret manager then takes effect without a
// restart. Both resolve the credential through the same Resolve method.
package secret
