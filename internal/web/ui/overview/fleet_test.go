// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	fleetUI "github.com/nicholas-fedor/gpsu/internal/web/ui/fleet"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestFleet covers who controls each server's fans. Handing all to the iDRAC
// asks first and says for how long. Without it, no button shows.
func TestFleet(t *testing.T) {
	t.Parallel()

	fans := FanControl{Servers: []Server{{Control: ui.ControlView{Server: "r730xd", Label: "Curve · 11%"}, Running: true}}}

	html := uitest.Render(t, fleet(Fleet{HandAll: "1 hour", FanControl: fans}, "token"))
	for _, part := range []string{
		"data-fan-control", "Curve · 11%", `popovertarget="hand-all"`, `action="/servers/hand-all"`,
		`name="_csrf" value="token"`, "to the iDRAC for 1 hour?", `popovertargetaction="hide"`,
	} {
		assert.Contains(t, html, part)
	}

	html = uitest.Render(t, fleet(Fleet{HandAll: "", FanControl: fans}, "token"))
	assert.Contains(t, html, "Curve · 11%")
	assert.NotContains(t, html, "hand-all")
}

// TestLiveFanControl covers who controls the fans on an open Overview. A small
// fleet gets a badge for each server. A running server's badge opens its page. A
// stopped server's opens the servers that need attention. A larger fleet gets the
// summary instead.
func TestLiveFanControl(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, LiveFanControl(FanControl{Servers: []Server{
		{Control: ui.ControlView{Server: "r640", Label: "Stopped", Tone: ui.ToneCritical}, Running: false},
		{Control: ui.ControlView{Server: "r730xd", Label: "Curve · 11%", Tone: ui.ToneNormal}, Running: true},
	}}))

	for _, part := range []string{
		`<hx-partial hx-target="[data-fan-control]" hx-swap="innerMorph">`,
		`<a id="fans-r640" href="/servers?filter=attention"`, "Stopped",
		`<a id="fans-r730xd" href="/servers/r730xd"`, "Curve · 11%",
	} {
		assert.Contains(t, html, part)
	}

	html = uitest.Render(t, LiveFanControl(FanControl{Summary: &fleetUI.Summary{Total: 7}}))
	assert.Contains(t, html, `hx-target="[data-fan-control]"`)
	assert.Contains(t, html, ">7 servers<")
	assert.NotContains(t, html, "Curve · 11%")
}
