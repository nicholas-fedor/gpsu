// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/auth"
)

// TestIsAdmin covers which roles see the admin pages.
func TestIsAdmin(t *testing.T) {
	t.Parallel()

	for role, want := range map[auth.Role]bool{
		auth.RoleAdmin: true, auth.RoleOperator: false, auth.RoleViewer: false, "": false,
	} {
		shell := Shell{Role: role}
		assert.Equal(t, want, shell.IsAdmin(), "%+v", role)
	}
}

// TestDotClass covers each tone's status dot, and the normal one for an
// unknown tone.
func TestDotClass(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "bg-critical", dotClass(ToneCritical))
	assert.Equal(t, "bg-warn", dotClass(ToneWarn))
	assert.Equal(t, dotClass(ToneNormal), dotClass("unknown"))
}
