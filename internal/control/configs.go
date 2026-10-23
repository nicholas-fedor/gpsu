// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"maps"
	"slices"
)

// Configs holds controller configurations by server name. It answers the
// lookups the web pages make of a fixed set of servers.
type Configs map[string]Config

// Config returns a server's configuration.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - Config: the configuration.
//   - bool: false for an unknown server.
func (c Configs) Config(name string) (Config, bool) {
	found, ok := c[name]

	return found, ok
}

// Names returns every server's name in order.
//
// Returns:
//   - []string: the names.
func (c Configs) Names() []string {
	return slices.Sorted(maps.Keys(c))
}
