// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fleet

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestPage covers the Servers page. Each running server links to its page and
// shows who runs its fans and its readings. The live stream can reach the
// badge and each reading. A stopped server has no page and says why it
// stopped. The toolbar narrows the list. Without servers the page says who
// adds them. With servers but no match it says nothing matches.
func TestPage(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, Page(View{
		Controls: ui.ListControls{Path: "/servers", Search: "Search servers", Filters: []ui.Filter{{Key: "", Label: "All", Count: 1}}},
		Rows: []Row{{
			Control:  ui.ControlView{Server: "r730xd", Label: "Curve · 10%", Detail: "", Tone: ui.ToneNormal},
			Readings: Readings{CPU: "44 °C", Inlet: "22 °C", Fans: "10% · 3240 rpm", Power: "174 W"},
			Running:  true,
		}, {
			Control: ui.ControlView{
				Server: "r640-nas", Label: "Stopped", Detail: "Its template doesn't exist.", Tone: ui.ToneCritical,
			},
			Readings: Readings{CPU: "–", Inlet: "–", Fans: "–", Power: "–"},
			Running:  false,
		}},
		HasServers: true,
	}))

	for _, part := range []string{
		`href="/servers/r730xd"`, `data-control-badge="r730xd"`, ">Curve · 10%<", `data-fleet-cpu="r730xd">44`,
		`data-fleet-inlet="r730xd">22`, `data-fleet-fans="r730xd">10% · 3240 rpm<`, `data-fleet-power="r730xd">174 W<`,
		`aria-label="Search servers"`, `<span class="whitespace-nowrap font-semibold">r640-nas</span>`, ">Stopped<",
		"Its template doesn&#39;t exist.",
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, `href="/servers/r640-nas"`, "a stopped server has no page")

	empty := uitest.Render(t, Page(View{}))
	assert.Contains(t, empty, "No servers yet. Admins add them under Settings › Servers.")
	assert.NotContains(t, empty, `role="search"`)

	assert.Contains(t, uitest.Render(t, Page(View{HasServers: true})), "No servers match.")
}

// TestLiveReadings covers a live update of a row. Each reading reaches its
// own cell of that server.
func TestLiveReadings(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, LiveReadings("r730xd", Readings{CPU: "45 °C", Inlet: "23 °C", Fans: "12%", Power: "180 W"}))

	for _, part := range []string{
		`hx-target="[data-fleet-cpu=&#39;r730xd&#39;]"`, ">45 °C<", `hx-target="[data-fleet-inlet=&#39;r730xd&#39;]"`,
		`hx-target="[data-fleet-fans=&#39;r730xd&#39;]"`, ">12%<", `hx-target="[data-fleet-power=&#39;r730xd&#39;]"`, ">180 W<",
	} {
		assert.Contains(t, html, part)
	}
}

// TestSummaryBar covers the summary. The total opens the Servers page. Each
// kind of fan control opens its tab. The servers that need attention show
// by name with their badges. Those left out are counted. The live stream can
// replace it.
func TestSummaryBar(t *testing.T) {
	t.Parallel()

	summary := Summary{
		Kinds: []ui.Filter{{Key: "curve", Label: "Curve", Count: 20}, {Key: "passive", Label: "Passive", Count: 1}},
		Attention: []ui.ControlView{
			{Server: "r640-nas", Label: "Stopped", Detail: "", Tone: ui.ToneCritical},
			{Server: "r720", Label: "iDRAC auto", Detail: "", Tone: ui.ToneWarn},
		},
		Total: 24, Attending: 3, More: 1,
	}

	html := uitest.Render(t, SummaryBar(summary))

	for _, part := range []string{
		"data-fleet-summary", `href="/servers"`, ">24 servers<", `href="/servers?filter=curve"`,
		`href="/servers?filter=passive"`, `href="/servers?filter=attention"`, ">r640-nas<", ">Stopped<",
		">iDRAC auto<", "+1 more",
	} {
		assert.Contains(t, html, part)
	}

	calm := uitest.Render(t, SummaryBar(Summary{Kinds: summary.Kinds[:1], Total: 20}))
	assert.NotContains(t, calm, "Needs attention", "nothing needs attention, so nothing says so")

	assert.Contains(t, uitest.Render(t, LiveSummary(summary)), `hx-target="[data-fleet-summary]"`)
}
