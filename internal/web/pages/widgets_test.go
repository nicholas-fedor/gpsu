// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package pages

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/charts"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// now is the fixed current time of the widget tests.
var now = time.Date(2026, time.October, 21, 12, 0, 0, 0, time.UTC)

// emptyShell returns a shell with nothing in it.
//
// Returns:
//   - ui.Shell: the shell.
func emptyShell() ui.Shell {
	return ui.Shell{}
}

// builderFor returns a widget builder for a role over a harness's mocks.
//
// Parameters:
//   - h: the harness.
//   - role: the caller's role.
//
// Returns:
//   - *widgetBuilder: the builder.
func builderFor(h *harness, role auth.Role) *widgetBuilder {
	return &widgetBuilder{
		now:         now,
		app:         New(Deps{Users: h.users, Dashboards: h.boards, Charts: h.charts, History: h.events, Overrides: h.overrides, Live: h.hub}),
		catalogs:    map[string][]charts.SeriesInfo{},
		location:    time.UTC,
		policy:      access.DefaultPolicy(role),
		preferences: users.DefaultPreferences(),
	}
}

// chartWidget returns a chart widget of r730xd's series.
//
// Parameters:
//   - span: its range.
//   - metrics: its series' metrics.
//
// Returns:
//   - *dashboards.Widget: the widget.
func chartWidget(span access.Range, metrics ...store.Metric) *dashboards.Widget {
	widget := &dashboards.Widget{
		ID: "w1", Type: dashboards.WidgetChart, Server: "r730xd", Height: dashboards.HeightMedium, Range: span,
		Width: dashboards.WidthFull,
	}

	for _, metric := range metrics {
		widget.Series = append(widget.Series, dashboards.SeriesRef{Metric: metric, Key: ""})
	}

	return widget
}

// TestBuildReadings covers chart and value widgets: drawn from the
// readings in the user's units, cut to the role's range with a notice,
// hidden when the role may chart none of their metrics, and empty before
// any readings.
func TestBuildReadings(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)
	builder := builderFor(h, auth.RoleViewer)
	builder.preferences.Temperature = users.Fahrenheit

	catalog := []charts.SeriesInfo{{
		Server: "r730xd", Metric: store.MetricCPUMax, Unit: charts.UnitCelsius, Category: charts.CategoryTemperatures, ID: 7,
	}}
	h.charts.EXPECT().Catalog(mock.Anything, "r730xd", mock.Anything).Return(catalog, nil).Once()
	h.charts.EXPECT().Read(mock.Anything, mock.Anything, mock.MatchedBy(func(query charts.Query) bool {
		return query.From.Equal(now.Add(-24*time.Hour)) && len(query.IDs) == 1 && query.IDs[0] == 7
	})).Return(charts.Result{From: now.Add(-24 * time.Hour), To: now, StepSeconds: 300, Lines: []charts.Line{{
		Series:  catalog[0],
		Buckets: []store.Bucket{{Time: now.Add(-time.Hour), Min: 40, Avg: 50, Max: 60, Count: 2}},
	}}}, nil).Twice()

	view, visible, err := builder.build(t.Context(), chartWidget(access.RangeWeek, store.MetricCPUMax))
	require.NoError(t, err)
	require.True(t, visible)
	assert.Equal(t, "Last 24 hours", view.Notice)
	assert.Equal(t, "Last 7 days", view.Title)
	require.NotNil(t, view.Chart)
	assert.Equal(t, "°F", view.Chart.Lines[0].Unit)
	assert.InDelta(t, 122, view.Chart.Lines[0].Points[0].Avg, 1e-9)

	value := chartWidget(access.RangeDay, store.MetricCPUMax)
	value.Type = dashboards.WidgetValue

	view, visible, err = builder.build(t.Context(), value)
	require.NoError(t, err)
	require.True(t, visible)
	require.NotNil(t, view.Value)
	assert.Equal(t, "122", view.Value.Text)
	assert.Equal(t, "CPU hottest", view.Title)

	_, visible, err = builder.build(t.Context(), chartWidget(access.RangeDay, store.MetricReadDuration))
	require.NoError(t, err)
	assert.False(t, visible, "viewers may not chart connection health")

	view, visible, err = builder.build(t.Context(), chartWidget(access.RangeDay, store.MetricPower))
	require.NoError(t, err)
	assert.True(t, visible)
	assert.Equal(t, "No readings yet.", view.Empty)
	assert.Equal(t, "Power", view.Title)
}

// TestBuildFailures covers widgets whose series or readings cannot be read.
func TestBuildFailures(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleAdmin)
	builder := builderFor(h, auth.RoleAdmin)

	h.charts.EXPECT().Catalog(mock.Anything, "r730xd", mock.Anything).Return(nil, errors.New("gone")).Once()

	_, _, err := builder.build(t.Context(), chartWidget(access.RangeDay, store.MetricPower))
	require.Error(t, err)

	h.charts.EXPECT().Catalog(mock.Anything, "r730xd", mock.Anything).
		Return([]charts.SeriesInfo{{Metric: store.MetricPower, ID: 1, Unit: charts.UnitWatts}}, nil).Once()
	h.charts.EXPECT().Read(mock.Anything, mock.Anything, mock.Anything).Return(charts.Result{}, errors.New("gone")).Once()

	_, _, err = builder.build(t.Context(), chartWidget(access.RangeAll, store.MetricPower))
	require.Error(t, err)

	h.events.EXPECT().Events(mock.Anything, eventScan).Return(nil, errors.New("gone")).Once()

	_, _, err = builder.build(t.Context(), &dashboards.Widget{ID: "e", Type: dashboards.WidgetEvents, Server: "r730xd"})
	require.Error(t, err)

	_, visible, err := builder.build(t.Context(), &dashboards.Widget{ID: "x", Type: "map", Server: "r730xd"})
	require.NoError(t, err)
	assert.False(t, visible)
}

// TestBuildEvents covers the events widget: a server's overrides in range,
// with who set them only for a role that may see that, and hidden from a
// role that may not see fan control.
func TestBuildEvents(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)
	h.events.EXPECT().Events(mock.Anything, eventScan).Return([]store.Event{
		{Time: now.Add(-time.Hour), Actor: "nick", Action: "override-set", Server: "r730xd", Detail: "fixed 40%"},
		{Time: now.Add(-2 * time.Hour), Actor: "nick", Action: "override-clear", Server: "r730xd"},
		{Time: now.Add(-time.Hour), Actor: "gpsu", Action: "start", Server: "r730xd"},
		{Time: now.Add(-time.Hour), Actor: "nick", Action: "override-set", Server: "r720"},
		{Time: now.Add(-48 * time.Hour), Actor: "nick", Action: "override-set", Server: "r730xd"},
	}, nil).Twice()

	widget := &dashboards.Widget{ID: "e", Type: dashboards.WidgetEvents, Server: "r730xd", Range: access.RangeDay}

	viewer := builderFor(h, auth.RoleViewer)
	view, visible, err := viewer.build(t.Context(), widget)
	require.NoError(t, err)
	require.True(t, visible)
	require.Len(t, view.Events, 2)
	assert.Equal(t, "fixed 40%", view.Events[0].Detail)
	assert.Equal(t, "Wed 11:00", view.Events[0].Time)

	operator := builderFor(h, auth.RoleOperator)
	operator.preferences.Clock = users.Clock12
	view, _, err = operator.build(t.Context(), widget)
	require.NoError(t, err)
	assert.Equal(t, "fixed 40% by nick", view.Events[0].Detail)
	assert.Equal(t, "Wed 11:00 AM", view.Events[0].Time)

	blind := builderFor(h, auth.RoleViewer)
	delete(blind.policy.Grants, access.ChartControl)
	_, visible, err = blind.build(t.Context(), widget)
	require.NoError(t, err)
	assert.False(t, visible)
}

// TestBuildControl covers the fan control and server widgets' titles and
// states.
func TestBuildControl(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)
	builder := builderFor(h, auth.RoleViewer)

	for kind, title := range map[dashboards.WidgetType]string{
		dashboards.WidgetControl: "Fan control", dashboards.WidgetServer: "r730xd",
	} {
		view, visible, err := builder.build(t.Context(), &dashboards.Widget{ID: "c", Type: kind, Server: "r730xd"})
		require.NoError(t, err)
		require.True(t, visible)
		assert.Equal(t, title, view.Title)
		require.NotNil(t, view.Control)
		assert.Equal(t, "Curve · 12%", view.Control.Label)
	}
}

// TestHelpers covers naming ranges and series, and titles.
func TestHelpers(t *testing.T) {
	t.Parallel()

	for length, name := range map[time.Duration]string{
		time.Hour: "hour", 6 * time.Hour: "6 hours", 24 * time.Hour: "24 hours", 30 * 24 * time.Hour: "30 days",
	} {
		assert.Equal(t, name, describeRange(length))
	}

	assert.Equal(t, "CPU Temp 0x0e", styleOf(&charts.SeriesInfo{
		Metric: store.MetricCPUTemperature, Key: "0x0e", Label: "Temp",
	}).label)
	assert.Equal(t, "humidity", styleOf(&charts.SeriesInfo{Metric: "humidity"}).label)
	assert.Equal(t, "Mine", titleOr("Mine", "Fallback"))
	assert.Equal(t, "Fallback", titleOr("", "Fallback"))
}
