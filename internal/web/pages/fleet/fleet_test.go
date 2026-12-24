// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fleet

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/inventory"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	fleetUI "github.com/nicholas-fedor/gpsu/internal/web/ui/fleet"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestShow covers the Servers page for a viewer. It lists the server with who
// runs its fans. It follows the live stream with its search and its tab. The tabs
// count each kind of fan control. A tab or a search that matches nothing says so.
func TestShow(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	New(Deps{Frame: h.Frame, Live: h.Hub}).Register(h.Router())

	reply := h.Get(t, "/servers")
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"<title>Servers · gpsu</title>", `href="/servers/r730xd"`, `data-control-badge="r730xd"`, "Curve · 12%",
		`data-fleet-fans="r730xd">12%<`, `hx-sse:connect="/live?fleet=on"`,
	} {
		assert.Contains(t, reply.Body, part)
	}

	assert.Regexp(t, uitest.ShownTab("All", 1), reply.Body)
	assert.Regexp(t, uitest.Tab("Curve", 1), reply.Body)
	assert.Regexp(t, uitest.Tab("Needs attention", 0), reply.Body)

	assert.Contains(t, h.Get(t, "/servers?filter=attention&q=r7").Body,
		`hx-sse:connect="/live?fleet=on&amp;filter=attention&amp;q=r7"`)
	assert.Contains(t, h.Get(t, "/servers?filter=attention").Body, "No servers match.")
	assert.Contains(t, h.Get(t, "/servers?q=r999").Body, "No servers match.")
	assert.Contains(t, h.Get(t, "/servers?q=R730").Body, `href="/servers/r730xd"`, "a search ignores case")
}

// TestShowStopped covers a server whose fan control didn't start. The page
// lists it from the server list with why it stopped. Needs attention counts
// it. The kinds of fan control don't. The tab's icon carries the critical
// mark.
func TestShowStopped(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	servers := mocks.NewMockInventory(t)
	servers.EXPECT().List(mock.Anything).Return([]inventory.Server{
		{Settings: config.Server{Name: "r640-nas"}, Problem: "Its template doesn't exist.", Running: false},
		{Settings: config.Server{Name: pagetest.Server}, Running: true},
	}, nil)

	h.UseInventory(servers)

	New(Deps{Frame: h.Frame, Live: h.Hub}).Register(h.Router())

	reply := h.Get(t, "/servers?filter=attention")
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, ">Stopped<")
	assert.Contains(t, reply.Body, "Its template doesn&#39;t exist.")
	assert.NotContains(t, reply.Body, `href="/servers/r730xd" class="whitespace-nowrap font-semibold text-accent-text`,
		"the running server needs no attention")
	assert.Regexp(t, uitest.ShownTab("Needs attention", 1), reply.Body)
	assert.Regexp(t, uitest.Tab("All", 2), reply.Body)
	assert.Regexp(t, uitest.Tab("Curve", 1), reply.Body)
	assert.Contains(t, reply.Body, `href="/static/favicon-critical.`)
}

// TestShowPassive covers a server in passive mode. Its label warns, but it needs
// no attention. Passive mode is someone's choice.
func TestShowPassive(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	h.Hub.Record(pagetest.Server, &control.Sample{Passive: true})
	New(Deps{Frame: h.Frame, Live: h.Hub}).Register(h.Router())

	reply := h.Get(t, "/servers")
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Regexp(t, uitest.Tab("Passive", 1), reply.Body)
	assert.Regexp(t, uitest.Tab("Needs attention", 0), reply.Body)
}

// TestShowListFails covers a server list that can't be read.
func TestShowListFails(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	servers := mocks.NewMockInventory(t)
	servers.EXPECT().List(mock.Anything).Return(nil, errors.New("database gone"))

	h.UseInventory(servers)

	New(Deps{Frame: h.Frame, Live: h.Hub}).Register(h.Router())

	assert.Equal(t, http.StatusInternalServerError, h.Get(t, "/servers").Status)
}

// TestSummary covers the summary the Overview shows of a large fleet. It
// counts the kinds of fan control in use and leaves out those with none. It
// names the servers that need attention, at most five, and counts the rest.
func TestSummary(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	stored := make([]inventory.Server, 0, 7)
	stored = append(stored, inventory.Server{Settings: config.Server{Name: pagetest.Server}, Running: true})

	for _, name := range []string{"a1", "a2", "a3", "a4", "a5", "a6"} {
		stored = append(stored, inventory.Server{Settings: config.Server{Name: name}, Problem: "Stopped.", Running: false})
	}

	servers := mocks.NewMockInventory(t)
	servers.EXPECT().List(mock.Anything).Return(stored, nil)

	h.UseInventory(servers)

	summary, err := New(Deps{Frame: h.Frame, Live: h.Hub}).Summary(t.Context())
	require.NoError(t, err)

	assert.Equal(t, 7, summary.Total)
	assert.Equal(t, []ui.Filter{{Key: "curve", Label: "Curve", Count: 1}}, summary.Kinds)
	assert.Equal(t, 6, summary.Attending)
	require.Len(t, summary.Attention, 5)
	assert.Equal(t, "Stopped", summary.Attention[0].Label)
	assert.Equal(t, 1, summary.More)
}

// TestSummaryFails covers a server list that can't be read.
func TestSummaryFails(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	servers := mocks.NewMockInventory(t)
	servers.EXPECT().List(mock.Anything).Return(nil, errors.New("database gone"))

	h.UseInventory(servers)

	_, err := New(Deps{Frame: h.Frame, Live: h.Hub}).Summary(t.Context())
	require.Error(t, err)
}

// TestList covers the list the live stream keeps current. A server joins the
// Needs attention tab once it needs some. Spaces around the search don't count.
func TestList(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	page, preferences := New(Deps{Frame: h.Frame, Live: h.Hub}), users.DefaultPreferences()

	list, err := page.List(t.Context(), " r7 ", "attention", &preferences)
	require.NoError(t, err)
	assert.Empty(t, list.Rows)

	h.Hub.Record(pagetest.Server, &control.Sample{
		Mode: control.ModeAuto, Command: control.Command{Reason: control.ReasonTooWarm},
	})

	list, err = page.List(t.Context(), " r7 ", "attention", &preferences)
	require.NoError(t, err)
	require.Len(t, list.Rows, 1)
	assert.Equal(t, "iDRAC auto", list.Rows[0].Control.Label)
}

// TestReadingsOf covers a server's readings in the list. The hottest CPU is
// the CPU that reads highest. Temperatures follow the viewer's unit. The fans
// carry their average speed. A server without a sample reads nothing.
func TestReadingsOf(t *testing.T) {
	t.Parallel()

	percent, watts := uint8(10), uint16(174)
	sample := &live.Sample{
		CommandPercent: &percent, PowerWatts: &watts,
		Temperatures: []live.Temperature{
			{Name: "Temp", Role: control.RoleCPU, Celsius: 44},
			{Name: "Temp", Role: control.RoleCPU, Celsius: 47},
			{Name: "Inlet Temp", Role: control.RoleInlet, Celsius: 22},
			{Name: "Exhaust Temp", Role: control.RoleExhaust, Celsius: 35},
		},
		Fans: []live.Fan{{Name: "Fan1", RPM: 3000}, {Name: "Fan2", RPM: 3600}},
	}

	celsius := users.DefaultPreferences()
	assert.Equal(t, fleetUI.Readings{
		CPU: "47 °C", Inlet: "22 °C", Fans: "10% · 3300 rpm", Power: "174 W",
	}, readingsOf(sample, &celsius))

	fahrenheit := users.DefaultPreferences()
	fahrenheit.Temperature = users.Fahrenheit
	assert.Equal(t, "71.6 °F", readingsOf(sample, &fahrenheit).Inlet)

	assert.Equal(t, fleetUI.Readings{CPU: "–", Inlet: "–", Fans: "–", Power: "–"}, readingsOf(nil, &celsius))
	assert.Equal(t, "10%", readingsOf(&live.Sample{CommandPercent: &percent}, &celsius).Fans, "no fans read, no average")
}
