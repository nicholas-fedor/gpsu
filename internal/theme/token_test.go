// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestTokens covers the token list. Every token is known and listed once.
// A caller cannot change the list through the copy it gets.
func TestTokens(t *testing.T) {
	t.Parallel()

	all := AllTokens()
	assert.Len(t, all, 36)

	seen := map[Token]bool{}
	for _, token := range all {
		assert.True(t, token.Known(), "%+v", token)
		assert.False(t, seen[token], "listed once: %s", token)
		seen[token] = true
	}

	all[0] = "changed"
	assert.Equal(t, Background, AllTokens()[0])
	assert.False(t, Token("changed").Known())
}
