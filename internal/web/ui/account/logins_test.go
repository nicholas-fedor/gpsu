// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestLoginsCard covers the logins table. Every other login has a revoke
// form. This browser's login does not.
func TestLoginsCard(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, loginsCard([]ui.Login{
		{ID: "l1", Kind: "Browser", Client: "Firefox on Linux", Address: "10.0.20.14", Current: true},
		{ID: "l2", Kind: "CLI", Client: "gpsu CLI", Address: "10.0.20.15", Started: "10-14 09:30"},
	}, "token"))

	assert.Contains(t, html, "Firefox on Linux")
	assert.Contains(t, html, "This browser")
	assert.Contains(t, html, `action="/account/logins/l2/revoke"`)
	assert.NotContains(t, html, `action="/account/logins/l1/revoke"`)
	assert.Equal(t, 1, strings.Count(html, ">Revoke<"))
}
