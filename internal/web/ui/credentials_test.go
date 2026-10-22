// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestLoginsTable covers the logins table. Every other login has a revoke
// form under the base path. This browser's login does not. An empty list
// says so.
func TestLoginsTable(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, LoginsTable([]Login{
		{ID: "l1", Kind: "Browser", Client: "Firefox on Linux", Address: "10.0.20.14", Current: true},
		{ID: "l2", Kind: "CLI", Client: "Command line", Address: "10.0.20.15", Started: "10-14 09:30"},
	}, "/users/sam", "token"))

	assert.Contains(t, html, "Firefox on Linux")
	assert.Contains(t, html, "This browser")
	assert.Contains(t, html, `action="/users/sam/logins/l2/revoke"`)
	assert.NotContains(t, html, `/logins/l1/revoke`)
	assert.Equal(t, 1, strings.Count(html, ">Revoke<"))
	assert.Contains(t, uitest.Render(t, LoginsTable(nil, "/account", "token")), "No active logins.")
}

// TestTokensTable covers the tokens table. A token that ends soon stands out.
// Each token has a revoke form under the base path. An empty list says so.
func TestTokensTable(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, TokensTable([]Token{
		{ID: "t1", Name: "cron", LastUsed: "never", Expires: "2026-10-28", Soon: true},
	}, "/account", "token"))

	assert.Contains(t, html, "id t1")
	assert.Contains(t, html, "text-warn-text")
	assert.Contains(t, html, `action="/account/tokens/t1/revoke"`)
	assert.Contains(t, uitest.Render(t, TokensTable(nil, "/account", "token")), "No tokens yet.")
}
