// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package util

import "strconv"

// Counted says how many of a thing there are. One thing takes the singular.
// Any other count adds an "s".
//
// Parameters:
//   - count: how many.
//   - thing: what, in the singular, such as "server".
//
// Returns:
//   - string: the count and the thing, such as "1 server" or "2 servers".
func Counted(count int, thing string) string {
	if count == 1 {
		return "1 " + thing
	}

	return strconv.Itoa(count) + " " + thing + "s"
}
