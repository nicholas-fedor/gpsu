// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package uitest

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestTabs covers the tab patterns. A tab matches by its label and count. Only
// the tab shown matches as shown.
func TestTabs(t *testing.T) {
	t.Parallel()

	shown := `<a href="/x" aria-current="page">All <span class="chip">3</span></a>`
	other := `<a href="/x?filter=a">Admins <span class="chip">1</span></a>`

	assert.Regexp(t, ShownTab("All", 3), shown)
	assert.Regexp(t, Tab("All", 3), shown)
	assert.Regexp(t, Tab("Admins", 1), other)
	assert.NotRegexp(t, ShownTab("Admins", 1), other)
	assert.NotRegexp(t, Tab("Admins", 2), other)
}
