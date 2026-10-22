// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestTokensCard covers the tokens table and the create form. A token that
// ends soon stands out. The form starts on the default lifetime. A role that
// may not create tokens sees only the table.
func TestTokensCard(t *testing.T) {
	t.Parallel()

	tokens := Tokens{
		Access: "Tokens only read", Lifetime: "2160h0m0s", CanCreate: true,
		Lifetimes: []Option{{Value: "168h0m0s", Label: "7 days"}, {Value: "2160h0m0s", Label: "90 days"}},
		List:      []ui.Token{{ID: "t1", Name: "cron", LastUsed: "never", Expires: "10-28", Soon: true}},
	}

	html := uitest.Render(t, tokensCard(tokens, "token"))
	assert.Contains(t, html, "For scripts. Tokens only read.")
	assert.Contains(t, html, "id t1")
	assert.Contains(t, html, "text-warn-text")
	assert.Contains(t, html, `action="/account/tokens/t1/revoke"`)
	assert.Contains(t, html, `<option value="2160h0m0s" selected>90 days</option>`)
	assert.Contains(t, html, `action="/account/tokens"`)

	tokens.CanCreate, tokens.List = false, nil

	html = uitest.Render(t, tokensCard(tokens, "token"))
	assert.Contains(t, html, "No tokens yet.")
	assert.NotContains(t, html, `action="/account/tokens"`)
}

// TestCreatedDialog covers a new token's secret. It shows once with a warning
// that says so.
func TestCreatedDialog(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, createdDialog(Created{
		Name: "cron", Access: "Read only", Expires: "2027-01-19", Secret: "gpsu_ABC_def",
	}))
	assert.Contains(t, html, `role="alertdialog"`)
	assert.Contains(t, html, "This is the only time gpsu shows it.")
	assert.Contains(t, html, `value="gpsu_ABC_def"`)
	assert.Contains(t, html, `href="/account"`)
}
