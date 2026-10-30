// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// TestEditorAdd covers adding a widget. The editor opens on a new chart of
// the first server. Its series list by category. Applying adds the widget
// with the series chosen.
func TestEditorAdd(t *testing.T) {
	t.Parallel()

	h := newEditFixture(t, auth.RoleViewer)
	draft := draftOfMine()

	reply := h.step(t, &draft, url.Values{"op": {"add"}})
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, "Add widget")
	assert.Contains(t, reply.Body, "Temperatures")
	assert.Contains(t, reply.Body, "CPU hottest")
	assert.Contains(t, reply.Body, `name="editor.range" value="24h" checked`, "a viewer's longest range up to a day")

	reply = h.step(t, &draft, url.Values{
		"op": {"apply:wnew"}, "editor.type": {"value"}, "editor.title": {" Inlet now "}, "editor.server": {"r730xd"},
		"editor.range": {"1h"}, "editor.series": {"inlet_temperature|"}, "editor.band": {"on"},
		"editor.shadeAnticipation": {"on"},
	})
	require.Equal(t, http.StatusOK, reply.Status)

	stepped := draftOf(t, reply.Body)
	require.Len(t, stepped.Layout.Widgets, 3)

	added := stepped.Layout.Widgets[2]
	assert.Equal(t, "wnew", added.ID)
	assert.Equal(t, dashboards.WidgetValue, added.Type)
	assert.Equal(t, "Inlet now", added.Title)
	assert.Equal(t, access.RangeHour, added.Range)
	assert.Equal(t, []dashboards.SeriesRef{{Metric: store.MetricInletTemperature, Key: ""}}, added.Series)
	assert.True(t, added.Options.Band)
	assert.True(t, added.Options.ShadeAnticipation)
	assert.False(t, added.Options.ShadeIDRAC)
	assert.Equal(t, newWidth, added.Width)
}

// TestEditorEdit covers editing a widget on the dashboard. The editor shows
// its series as chosen. Choosing a server redraws the editor. Applying
// replaces the widget in place.
func TestEditorEdit(t *testing.T) {
	t.Parallel()

	h := newEditFixture(t, auth.RoleOperator)
	draft := draftOfMine()

	reply := h.step(t, &draft, url.Values{"op": {"edit:w2"}})
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, "Edit widget")
	assert.Contains(t, reply.Body, `value="cpu_max_temperature|" checked`)

	reply = h.step(t, &draft, url.Values{"op": {"pick:w2"}, "editor.server": {"r730xd"}, "editor.type": {"chart"}})
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, "Edit widget")
	assert.NotContains(t, reply.Body, `value="cpu_max_temperature|" checked`, "the form chose no series")

	reply = h.step(t, &draft, url.Values{
		"op": {"apply:w2"}, "editor.type": {"events"}, "editor.server": {"r730xd"}, "editor.range": {"24h"},
	})
	require.Equal(t, http.StatusOK, reply.Status)

	stepped := draftOf(t, reply.Body)
	require.Len(t, stepped.Layout.Widgets, 2)
	assert.Equal(t, dashboards.WidgetEvents, stepped.Layout.Widgets[1].Type)
	assert.Equal(t, "w2", stepped.Layout.Widgets[1].ID)
}

// TestBlankWidget covers a new widget. It shows the first server over a day for
// a role that may chart a day. It shows an hour for one that may not. Without
// servers it shows none.
func TestBlankWidget(t *testing.T) {
	t.Parallel()

	page := New(Deps{Servers: func() []string { return []string{"r730xd"} }})
	assert.Equal(t, "r730xd", page.blankWidget(access.DefaultPolicy(auth.RoleViewer)).Server)
	assert.Equal(t, access.RangeDay, page.blankWidget(access.DefaultPolicy(auth.RoleViewer)).Range)

	limited := access.DefaultPolicy(auth.RoleViewer)
	limited.LongestRange = access.RangeHour
	assert.Equal(t, access.RangeHour, page.blankWidget(limited).Range)
	assert.Empty(t, New(Deps{Servers: func() []string { return nil }}).blankWidget(limited).Server)
}
