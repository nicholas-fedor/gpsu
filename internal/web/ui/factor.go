// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import "strings"

// keyGroup is how many characters of an app's key go in each group.
const keyGroup = 4

// keyGroups splits an app's key into groups of four characters.
//
// Parameters:
//   - key: the key in base32.
//
// Returns:
//   - string: the groups, separated by spaces.
func keyGroups(key string) string {
	groups := make([]string, 0, (len(key)+keyGroup-1)/keyGroup)

	for start := 0; start < len(key); start += keyGroup {
		groups = append(groups, key[start:min(start+keyGroup, len(key))])
	}

	return strings.Join(groups, " ")
}
