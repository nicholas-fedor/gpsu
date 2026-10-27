// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import "strings"

// SecondFactor is a local account's second factor as the account pages show
// it.
type SecondFactor struct {
	// Added says when the app was added, such as "10-21 08:40", or is "".
	Added string

	// LastUsed says when a code from the app was last used, or "never".
	LastUsed string

	// RecoveryCodes counts the unused recovery codes, such as "8".
	RecoveryCodes string

	// Passkeys counts the passkeys.
	Passkeys int

	// App reports an authenticator app.
	App bool

	// Enabled reports a second factor: an app or a passkey.
	Enabled bool
}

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
