// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fleet

import (
	"strings"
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
		`aria-label="Search servers"`, `<span class="whitespace-nowrap font-medium">r640-nas</span>`, ">Stopped<",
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

// TestLiveList covers a live update of the list. A page whose list isn't known
// gets the tabs and the rows. The search box goes only to the place that a page
// drawn without servers has for it. After that only what changed is sent. A new
// count sends the tabs. A new server sends the rows. Otherwise the servers with
// new readings send those.
func TestLiveList(t *testing.T) {
	t.Parallel()

	const tabs, rows, readings = `hx-target="[data-list-tabs]"`, `hx-target="[data-fleet-list]"`, "data-fleet-cpu=&#39;"
	const toolbar, search = `hx-target="[data-fleet-toolbar]" hx-swap="outerHTML"`, `type="search"`

	view := func(count int, rows ...Row) *View {
		return &View{
			Controls: ui.ListControls{Path: "/servers", Filters: []ui.Filter{{Key: "", Label: "All", Count: count}}},
			Rows:     rows, HasServers: true,
		}
	}

	cool := Row{Control: ui.ControlView{Server: "r730xd"}, Readings: Readings{CPU: "45 °C", Fans: "12%"}, Running: true}
	warm := Row{Control: ui.ControlView{Server: "r730xd"}, Readings: Readings{CPU: "50 °C", Fans: "20%"}, Running: true}
	other := Row{Control: ui.ControlView{Server: "r640"}, Readings: Readings{CPU: "40 °C"}, Running: true}

	page, first := uitest.Render(t, Page(*view(1, cool))), uitest.Render(t, LiveList(nil, *view(1, cool)))

	for _, target := range []string{"data-list-tabs", "data-fleet-list"} {
		assert.Contains(t, page, target)
		assert.Contains(t, first, `hx-target="[`+target+`]" hx-swap="innerMorph"`)
	}

	assert.Contains(t, first, `<tr id="server-r730xd"`)
	assert.Regexp(t, uitest.ShownTab("All", 1), first)
	assert.Contains(t, first, toolbar)
	assert.Equal(t, 1, strings.Count(first, search), "only the toolbar holds the search box")
	assert.NotContains(t, page, "data-fleet-toolbar", "a page with a search box keeps it")

	assert.Contains(t, uitest.Render(t, Page(View{})), "data-fleet-toolbar")
	assert.NotContains(t, uitest.Render(t, LiveList(nil, View{})), search, "there is nothing to search")
	assert.Contains(t, uitest.Render(t, LiveList(&View{}, *view(1, cool))), toolbar, "the first server joined")

	assert.Empty(t, uitest.Render(t, LiveList(view(1, cool), *view(1, cool))), "nothing changed")

	counted := uitest.Render(t, LiveList(view(1, cool), *view(2, cool)))
	assert.Contains(t, counted, tabs)
	assert.NotContains(t, counted, rows)

	joined := uitest.Render(t, LiveList(view(1, cool), *view(1, other, cool)))
	assert.Contains(t, joined, rows)
	assert.NotContains(t, joined, tabs)
	assert.NotContains(t, joined, readings, "the rows already hold them")

	read := uitest.Render(t, LiveList(view(1, other, cool), *view(1, other, warm)))
	assert.NotContains(t, read, tabs)
	assert.NotContains(t, read, rows)
	assert.NotContains(t, read, "r640", "its readings didn't change")

	for _, part := range []string{
		`hx-target="[data-fleet-cpu=&#39;r730xd&#39;]"`, ">50 °C<", `hx-target="[data-fleet-inlet=&#39;r730xd&#39;]"`,
		`hx-target="[data-fleet-fans=&#39;r730xd&#39;]"`, ">20%<", `hx-target="[data-fleet-power=&#39;r730xd&#39;]"`,
	} {
		assert.Contains(t, read, part)
	}
}

// TestSameServers covers when the rows have to be sent again. New readings or
// another fan control label of a running server don't call for it. A server that
// joins, stops, or stops for another reason does.
func TestSameServers(t *testing.T) {
	t.Parallel()

	view := func(rows ...Row) *View { return &View{Rows: rows, HasServers: true} }

	running := Row{Control: ui.ControlView{Server: "r730xd", Label: "Curve · 10%"}, Running: true}
	warmer := Row{Control: ui.ControlView{Server: "r730xd", Label: "Curve · 12%"}, Readings: Readings{CPU: "50 °C"}, Running: true}
	other := Row{Control: ui.ControlView{Server: "r640", Label: "Curve · 10%"}, Running: true}
	stopped := Row{Control: ui.ControlView{Server: "r730xd", Label: "Stopped", Detail: "No template."}}
	refused := Row{Control: ui.ControlView{Server: "r730xd", Label: "Stopped", Detail: "No seal key."}}

	assert.True(t, view(running).sameServers(view(running)))
	assert.True(t, view(running).sameServers(view(warmer)))
	assert.False(t, view(running).sameServers(view(other, running)), "a server joined")
	assert.False(t, view(running).sameServers(view(other)), "another server took its place")
	assert.False(t, view(running).sameServers(view(stopped)))
	assert.False(t, view(stopped).sameServers(view(refused)))
	assert.False(t, (&View{}).sameServers(&View{HasServers: true}), "the first server joined")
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
