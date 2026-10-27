// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestAppKey covers an app's key in groups of four. A last group may be
// shorter.
func TestAppKey(t *testing.T) {
	t.Parallel()

	assert.Contains(t, uitest.Render(t, AppKey("JBSWY3DPEHPK3PXPJB")), ">JBSW Y3DP EHPK 3PXP JB</code>")
	assert.Empty(t, keyGroups(""))
}

// TestRecoveryCodes covers the list of recovery codes. Each code is an item.
func TestRecoveryCodes(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, RecoveryCodes([]string{"K7QF2-MXR9W", "A2Z6M-HJ7KD"}))
	assert.Contains(t, html, `aria-label="Recovery codes"`)
	assert.Contains(t, html, "<li>K7QF2-MXR9W</li><li>A2Z6M-HJ7KD</li>")
}
