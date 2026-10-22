// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestFleet covers who controls each server's fans. Each server links to
// its page with a badge the live stream updates. Handing all to the iDRAC
// asks first and says for how long. Without it, no button shows.
func TestFleet(t *testing.T) {
	t.Parallel()

	servers := []ui.ControlView{{Server: "r730xd", Label: "Curve · 11%", Detail: "", Tone: ui.ToneNormal}}

	html := uitest.Render(t, fleet(Fleet{HandAll: "1 hour", Servers: servers}, "token"))
	for _, part := range []string{
		`href="/servers/r730xd"`, `<span data-control-badge="r730xd">`, "Curve · 11%", `popovertarget="hand-all"`,
		`action="/servers/hand-all"`, `name="_csrf" value="token"`, "to the iDRAC for 1 hour?",
		`popovertargetaction="hide"`,
	} {
		assert.Contains(t, html, part)
	}

	html = uitest.Render(t, fleet(Fleet{HandAll: "", Servers: servers}, "token"))
	assert.Contains(t, html, "Curve · 11%")
	assert.NotContains(t, html, "hand-all")
}
