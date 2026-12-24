// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestOverrideCard covers the override form. It offers a fixed speed and a
// hand-off when the role allows both. It chooses the hand-off when that is
// the only kind allowed.
func TestOverrideCard(t *testing.T) {
	t.Parallel()

	form := OverrideForm{
		Server: "r730xd", Percent: "30", MinPercent: "10", CanFixed: true, CanHandOff: true,
		Durations: []DurationOption{
			{Value: "15m0s", Label: "15 minutes", Selected: false}, {Value: "1h0m0s", Label: "1 hour", Selected: true},
		},
	}

	html := uitest.Render(t, overrideCard(form))
	assert.Contains(t, html, `action="/servers/r730xd/override"`)
	assert.Contains(t, html, `method="get"`, "the form only reviews the override")
	assert.Contains(t, html, `value="fixed" checked`)
	assert.Contains(t, html, `name="percent" value="30" min="10"`)
	assert.Contains(t, html, `<option value="1h0m0s" selected>1 hour</option>`)
	assert.Contains(t, html, `<option value="15m0s">15 minutes</option>`)

	form.CanFixed = false

	html = uitest.Render(t, overrideCard(form))
	assert.NotContains(t, html, `value="fixed"`)
	assert.NotContains(t, html, `name="percent"`)
	assert.Contains(t, html, `value="auto" checked`)
}

// TestActiveCard covers the active override. It says who set it. It
// offers a way to end it only to a user who may.
func TestActiveCard(t *testing.T) {
	t.Parallel()

	active := ActiveOverride{Label: "Override · 30%", Ends: "Ends at 13:00", By: "Sam Reyes", CanEnd: true}

	html := uitest.Render(t, activeCard("r730xd", active, "token"))
	assert.Contains(t, html, "Override · 30%")
	assert.Contains(t, html, "set by Sam Reyes")
	assert.Contains(t, html, `action="/servers/r730xd/override/end"`)
	assert.Contains(t, html, `name="_csrf" value="token"`)

	active.By, active.CanEnd = "", false

	html = uitest.Render(t, activeCard("r730xd", active, "token"))
	assert.NotContains(t, html, "set by")
	assert.NotContains(t, html, "<form")
}

// TestConfirmDialog covers the confirmation with its question and
// consequence. The form carries the reviewed override. A link leads back.
func TestConfirmDialog(t *testing.T) {
	t.Parallel()

	confirm := OverrideConfirm{
		Question: "Hand r730xd to the iDRAC for 1 hour?", Detail: "The iDRAC sets the fan speed until 13:00.",
		Kind: "auto", Percent: "", Duration: "1h0m0s", Action: "Hand off to iDRAC",
	}

	html := uitest.Render(t, confirmDialog("r730xd", confirm, "token"))
	assert.Contains(t, html, `role="alertdialog"`)
	assert.Contains(t, html, confirm.Question)
	assert.Contains(t, html, confirm.Detail)
	assert.Contains(t, html, `method="post" action="/servers/r730xd/override"`)
	assert.Contains(t, html, `name="_csrf" value="token"`)
	assert.Contains(t, html, `name="kind" value="auto"`)
	assert.Contains(t, html, `name="duration" value="1h0m0s"`)
	assert.Contains(t, html, `href="/servers/r730xd"`)
	assert.Contains(t, html, "Hand off to iDRAC")
}
