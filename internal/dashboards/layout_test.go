// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package dashboards

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// chart returns a valid chart widget of r730xd.
//
// Parameters:
//   - id: the widget's ID.
//
// Returns:
//   - Widget: the widget.
func chart(id string) Widget {
	chart := widget(WidgetChart, "r730xd", 6, access.RangeDay)
	chart.ID = id
	chart.Series = []SeriesRef{{Metric: store.MetricCPUMax, Key: ""}}

	return chart
}

// TestDefault covers the built-in dashboard. One server gets a chart, values,
// fan control, and events. More servers get a card per server. Without
// servers, there are no widgets. Each layout is valid.
func TestDefault(t *testing.T) {
	t.Parallel()

	one := Default([]string{"r730xd"})
	require.Len(t, one.Widgets, 6)
	assert.Equal(t, WidgetChart, one.Widgets[0].Type)
	assert.Equal(t, 12, one.Widgets[0].Width)
	require.NoError(t, one.validate([]string{"r730xd"}, 12, 8))

	two := Default([]string{"r730xd", "r720"})
	require.Len(t, two.Widgets, 3)
	assert.Equal(t, WidgetServer, two.Widgets[1].Type)
	assert.Equal(t, "r720", two.Widgets[1].Server)
	require.NoError(t, two.validate([]string{"r730xd", "r720"}, 12, 8))

	assert.Empty(t, Default(nil).Widgets)
}

// TestLayoutValidate covers layouts that cannot be shown. Each is refused
// with [ErrInvalid].
func TestLayoutValidate(t *testing.T) {
	t.Parallel()

	servers := []string{"r730xd"}

	valid := Layout{Widgets: []Widget{chart("a"), chart("b")}}
	require.NoError(t, valid.validate(servers, 2, 1))

	broken := func(change func(*Widget)) Layout {
		widget := chart("a")
		change(&widget)

		return Layout{Widgets: []Widget{widget}}
	}

	for name, layout := range map[string]Layout{
		"too many widgets":     {Widgets: []Widget{chart("a"), chart("b"), chart("c")}},
		"repeated ID":          {Widgets: []Widget{chart("a"), chart("a")}},
		"no ID":                broken(func(w *Widget) { w.ID = "" }),
		"long ID":              broken(func(w *Widget) { w.ID = strings.Repeat("x", maxID+1) }),
		"long title":           broken(func(w *Widget) { w.Title = strings.Repeat("x", maxTitle+1) }),
		"unknown server":       broken(func(w *Widget) { w.Server = "r720" }),
		"odd width":            broken(func(w *Widget) { w.Width = 5 }),
		"odd height":           broken(func(w *Widget) { w.Height = "xl" }),
		"unknown range":        broken(func(w *Widget) { w.Range = "2w" }),
		"unknown type":         broken(func(w *Widget) { w.Type = "map" }),
		"chart without series": broken(func(w *Widget) { w.Series = nil }),
		"too many series": broken(func(w *Widget) {
			w.Series = append(w.Series, SeriesRef{Metric: store.MetricPower, Key: ""})
		}),
		"value with two series": broken(func(w *Widget) {
			w.Type = WidgetValue
			w.Series = append(w.Series, SeriesRef{Metric: store.MetricPower, Key: ""})
		}),
		"events with series": broken(func(w *Widget) { w.Type = WidgetEvents }),
		"unknown metric":     broken(func(w *Widget) { w.Series = []SeriesRef{{Metric: "humidity", Key: ""}} }),
	} {
		require.ErrorIs(t, layout.validate(servers, 2, 1), ErrInvalid, name)
	}
}
