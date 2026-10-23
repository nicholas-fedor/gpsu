// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestControlInner covers who controls the fans with its detail. The badge
// shows in its tone. The detail shows only when there is one.
func TestControlInner(t *testing.T) {
	t.Parallel()

	control := ControlView{Server: "r730xd", Label: "iDRAC", Detail: "CPU past 75 °C", Tone: ToneWarn}

	html := uitest.Render(t, ControlInner(control))
	assert.Contains(t, html, BadgeClass(ToneWarn))
	assert.Contains(t, html, ">iDRAC<")
	assert.Contains(t, html, "CPU past 75 °C")

	control.Detail = ""
	assert.NotContains(t, uitest.Render(t, ControlInner(control)), "text-text-muted")
}

// TestControlBadge covers who controls the fans as a badge alone.
func TestControlBadge(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, ControlBadge(ControlView{
		Server: "r730xd", Label: "Override · 30%", Detail: "Ends at 13:00", Tone: ToneInfo,
	}))
	assert.Contains(t, html, BadgeClass(ToneInfo))
	assert.Contains(t, html, ">Override · 30%<")
	assert.NotContains(t, html, "Ends at 13:00")
}
