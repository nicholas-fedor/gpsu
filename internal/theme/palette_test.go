// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestRoles covers the palette roles. Every role in the groups is known.
// Only surface, text, and accent are required. Every series role has a
// token.
func TestRoles(t *testing.T) {
	t.Parallel()

	var required []Role

	for _, group := range Groups() {
		for _, role := range group.Roles {
			assert.True(t, role.Known(), "%+v", role)

			if role.Required() {
				required = append(required, role)
			}
		}
	}

	assert.ElementsMatch(t, []Role{RoleSurface, RoleText, RoleAccent}, required)
	assert.False(t, Role("sidebar").Known())

	for i, role := range Groups()[2].Roles {
		assert.Equal(t, role, series[i].role)
	}
}
