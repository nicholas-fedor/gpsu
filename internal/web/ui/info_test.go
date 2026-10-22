// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestInfoTip covers an info tip. Its button opens its own note as a native
// popover.
func TestInfoTip(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, InfoTip("theme-tip", "System follows your device."))
	assert.Contains(t, html, `popovertarget="theme-tip"`)
	assert.Contains(t, html, `id="theme-tip" popover`)
	assert.Contains(t, html, "System follows your device.")
	assert.Contains(t, html, `aria-label="More about this"`)
}
