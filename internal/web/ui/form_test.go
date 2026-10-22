// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestDangerButton covers a small form that posts with the CSRF token.
func TestDangerButton(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, DangerButton("/account/logins/l1/revoke", "Revoke", "token"))
	assert.Contains(t, html, `method="post" action="/account/logins/l1/revoke"`)
	assert.Contains(t, html, `name="_csrf" value="token"`)
	assert.Contains(t, html, ">Revoke</button>")
}
