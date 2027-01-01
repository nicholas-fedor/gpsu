// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package widgets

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
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/widgets/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/chart"
)

// now is the fixed current time of the widget tests.
var now = time.Date(2026, time.October, 21, 12, 0, 0, 0, time.UTC)

// fixture is a widget builder's mocks over a harness's frame.
type fixture struct {
	// charts is the series and readings.
	charts *mocks.MockCharts

	// events is the audit log.
	events *mocks.MockEvents

	// page holds the frame.
	page *pagetest.Harness
}

// newFixture returns a fixture for a caller of a role.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *fixture: the fixture.
func newFixture(t *testing.T, role auth.Role) *fixture {
	t.Helper()

	return &fixture{charts: mocks.NewMockCharts(t), events: mocks.NewMockEvents(t), page: pagetest.New(t, role)}
}

// builderFor returns a widget builder for a role over a fixture's mocks.
//
// Parameters:
//   - h: the fixture.
//   - role: the caller's role.
//
// Returns:
//   - *Builder: the builder.
func builderFor(h *fixture, role auth.Role) *Builder {
	return &Builder{
		now:         now,
		deps:        Deps{Frame: h.page.Frame, Charts: h.charts, Configs: h.page.Configs, Events: h.events},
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

// TestBuildReadings covers chart and value widgets. They are drawn from the
// readings in the user's units. They are cut to the role's range with a notice.
// They are hidden when the role may chart none of their metrics. They are empty
// before any readings.
func TestBuildReadings(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleViewer)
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

	view, visible, err := builder.Build(t.Context(), chartWidget(access.RangeWeek, store.MetricCPUMax))
	require.NoError(t, err)
	require.True(t, visible)
	assert.Equal(t, "Last 24 hours", view.Notice)
	assert.Equal(t, "Last 7 days", view.Title)
	require.NotNil(t, view.Chart)
	assert.Equal(t, "°F", view.Chart.Lines[0].Unit)
	assert.InDelta(t, 122, view.Chart.Lines[0].Points[0].Avg, 1e-9)

	value := chartWidget(access.RangeDay, store.MetricCPUMax)
	value.Type = dashboards.WidgetValue

	view, visible, err = builder.Build(t.Context(), value)
	require.NoError(t, err)
	require.True(t, visible)
	require.NotNil(t, view.Value)
	assert.Equal(t, "122", view.Value.Text)
	assert.Equal(t, "CPU hottest", view.Title)

	_, visible, err = builder.Build(t.Context(), chartWidget(access.RangeDay, store.MetricReadDuration))
	require.NoError(t, err)
	assert.False(t, visible, "viewers may not chart connection health")

	view, visible, err = builder.Build(t.Context(), chartWidget(access.RangeDay, store.MetricPower))
	require.NoError(t, err)
	assert.True(t, visible)
	assert.Equal(t, "No readings yet.", view.Empty)
	assert.Equal(t, "Power", view.Title)
}

// TestChart covers a chart drawn alone. A chart the caller may see comes back
// drawn. One the role may not chart comes back nil. A failed read is an
// error.
func TestChart(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleViewer)
	builder := builderFor(h, auth.RoleViewer)
	catalog := []charts.SeriesInfo{{
		Server: "r730xd", Metric: store.MetricCPUMax, Unit: charts.UnitCelsius, Category: charts.CategoryTemperatures, ID: 7,
	}}
	h.charts.EXPECT().Catalog(mock.Anything, "r730xd", mock.Anything).Return(catalog, nil).Once()
	h.charts.EXPECT().Read(mock.Anything, mock.Anything, mock.Anything).Return(charts.Result{
		From: now.Add(-time.Hour), To: now, StepSeconds: 10, Lines: []charts.Line{{
			Series: catalog[0], Buckets: []store.Bucket{{Time: now.Add(-time.Minute), Min: 50, Avg: 50, Max: 50, Count: 1}},
		}},
	}, nil).Once()

	drawn, err := builder.Chart(t.Context(), chartWidget(access.RangeHour, store.MetricCPUMax))
	require.NoError(t, err)
	require.NotNil(t, drawn)
	assert.Equal(t, "CPU hottest", drawn.Lines[0].Label)

	drawn, err = builder.Chart(t.Context(), chartWidget(access.RangeHour, store.MetricReadDuration))
	require.NoError(t, err)
	assert.Nil(t, drawn, "viewers may not chart connection health")

	h.charts.EXPECT().Read(mock.Anything, mock.Anything, mock.Anything).Return(charts.Result{}, errors.New("gone")).Once()

	_, err = builder.Chart(t.Context(), chartWidget(access.RangeHour, store.MetricCPUMax))
	require.Error(t, err)
}

// TestBuildSpans covers the shading of anticipated load. Load anticipation
// ramped for is ramped. So is a ramp read before gpsu recorded the ramp
// expected. Load it held back for is expected. Neighboring points of one shade
// join. A chart without the option reads no anticipation. Nor
// does one whose points each cover an hour.
func TestBuildSpans(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleViewer)
	builder := builderFor(h, auth.RoleViewer)
	catalog := []charts.SeriesInfo{
		{Server: "r730xd", Metric: store.MetricCPUMax, Unit: charts.UnitCelsius, ID: 7},
		{Server: "r730xd", Metric: store.MetricAnticipationExpected, Unit: charts.UnitPercent, ID: 8},
		{Server: "r730xd", Metric: store.MetricAnticipation, Unit: charts.UnitPercent, ID: 9},
	}
	step := 5 * time.Minute
	at := func(points int) time.Time { return now.Add(-time.Duration(points) * step) }
	bucket := func(points int, most float64) store.Bucket {
		return store.Bucket{Time: at(points), Min: 0, Avg: most, Max: most, Count: 1}
	}
	cpu := charts.Result{From: now.Add(-24 * time.Hour), To: now, StepSeconds: step.Seconds(), Lines: []charts.Line{{
		Series: catalog[0], Buckets: []store.Bucket{bucket(1, 50)},
	}}}

	h.charts.EXPECT().Catalog(mock.Anything, "r730xd", mock.Anything).Return(catalog, nil).Once()
	h.charts.EXPECT().Read(mock.Anything, mock.Anything, mock.MatchedBy(func(query charts.Query) bool {
		return len(query.IDs) == 1
	})).Return(cpu, nil).Twice()
	h.charts.EXPECT().Read(mock.Anything, mock.Anything, mock.MatchedBy(func(query charts.Query) bool {
		return query.From.Equal(cpu.From) && len(query.IDs) == 2 && query.IDs[0] == 8 && query.IDs[1] == 9
	})).Return(charts.Result{From: cpu.From, To: now, StepSeconds: step.Seconds(), Lines: []charts.Line{
		{Series: catalog[1], Buckets: []store.Bucket{
			bucket(9, 8), bucket(8, 8), bucket(7, 0), bucket(6, 0), bucket(5, 0), bucket(4, 0), bucket(3, 8), bucket(2, 8),
			bucket(1, 0),
		}},
		{Series: catalog[2], Buckets: []store.Bucket{
			bucket(12, 8), bucket(11, 0), bucket(10, 0), bucket(9, 8), bucket(8, 8), bucket(7, 0), bucket(6, 0),
			bucket(5, 0), bucket(4, 0), bucket(3, 0), bucket(2, 0), bucket(1, 0),
		}},
	}}, nil).Once()

	widget := chartWidget(access.RangeDay, store.MetricCPUMax)
	widget.Options.ShadeAnticipation = true

	drawn, err := builder.Chart(t.Context(), widget)
	require.NoError(t, err)
	require.NotNil(t, drawn)
	assert.Equal(t, []chart.Span{
		{From: at(12), To: at(11), Shade: chart.ShadeRamped},
		{From: at(9), To: at(7), Shade: chart.ShadeRamped},
		{From: at(3), To: at(1), Shade: chart.ShadeExpected},
	}, drawn.Spans)

	drawn, err = builder.Chart(t.Context(), chartWidget(access.RangeDay, store.MetricCPUMax))
	require.NoError(t, err)
	assert.Empty(t, drawn.Spans, "the option is off")

	coarse := newFixture(t, auth.RoleViewer)
	cpu.StepSeconds = time.Hour.Seconds()

	coarse.charts.EXPECT().Catalog(mock.Anything, "r730xd", mock.Anything).Return(catalog, nil).Once()
	coarse.charts.EXPECT().Read(mock.Anything, mock.Anything, mock.Anything).Return(cpu, nil).Once()

	drawn, err = builderFor(coarse, auth.RoleViewer).Chart(t.Context(), widget)
	require.NoError(t, err)
	assert.Empty(t, drawn.Spans, "hour-long points shade nothing")
}

// TestBuildIDRACSpans covers the shading of the time the iDRAC ran the fans. A
// point of up to 10 minutes is shaded for one such reading. A longer one needs
// them in half of its readings. Nothing is read for a chart without the
// option, for a value, or for a role that may not see who controls the fans. A
// failed read is an error.
func TestBuildIDRACSpans(t *testing.T) {
	t.Parallel()

	catalog := []charts.SeriesInfo{{Server: "r730xd", Metric: store.MetricCPUMax, Unit: charts.UnitCelsius, ID: 7}}
	shading := chartWidget(access.RangeDay, store.MetricCPUMax)
	shading.Options.ShadeIDRAC = true

	value := chartWidget(access.RangeDay, store.MetricCPUMax)
	value.Type = dashboards.WidgetValue
	value.Options.ShadeIDRAC, value.Options.HandoffLines = true, true

	// fixtureOf returns a fixture whose one series has points of a step.
	fixtureOf := func(step time.Duration) *fixture {
		h := newFixture(t, auth.RoleViewer)
		h.charts.EXPECT().Catalog(mock.Anything, "r730xd", mock.Anything).Return(catalog, nil).Maybe()
		h.charts.EXPECT().Read(mock.Anything, mock.Anything, mock.Anything).Return(charts.Result{
			From: now.Add(-24 * time.Hour), To: now, StepSeconds: step.Seconds(), Lines: []charts.Line{{
				Series: catalog[0], Buckets: []store.Bucket{{Time: now.Add(-step), Min: 50, Avg: 50, Max: 50, Count: 1}},
			}},
		}, nil).Maybe()

		return h
	}

	for name, tt := range map[string]struct {
		step time.Duration
		want []int
	}{
		"short points": {step: 10 * time.Minute, want: []int{4, 1}},
		"long points":  {step: time.Hour, want: []int{3, 1}},
	} {
		h := fixtureOf(tt.step)
		at := func(points int) time.Time { return now.Add(-time.Duration(points) * tt.step) }

		h.charts.EXPECT().Control(mock.Anything, mock.Anything, "r730xd", charts.Query{
			From: now.Add(-24 * time.Hour), To: now, IDs: []int64{7}, Points: 300,
		}).Return([]store.ControlBucket{
			{Time: at(5), Ticks: 10, IDRACTicks: 0},
			{Time: at(4), Ticks: 10, IDRACTicks: 1},
			{Time: at(3), Ticks: 10, IDRACTicks: 5},
			{Time: at(2), Ticks: 10, IDRACTicks: 10},
			{Time: at(1), Ticks: 10, IDRACTicks: 0},
		}, nil).Once()

		drawn, err := builderFor(h, auth.RoleViewer).Chart(t.Context(), shading)
		require.NoError(t, err, name)
		assert.Equal(t, []chart.Span{{From: at(tt.want[0]), To: at(tt.want[1]), Shade: chart.ShadeIDRAC}}, drawn.Spans, name)
	}

	unread := builderFor(fixtureOf(time.Minute), auth.RoleViewer)

	view, _, err := unread.Build(t.Context(), value)
	require.NoError(t, err)
	require.NotNil(t, view.Value)
	assert.Empty(t, view.Value.Spark.Spans, "a value shades nothing")
	assert.Empty(t, view.Value.Spark.Limits, "a value marks no limit")

	drawn, err := unread.Chart(t.Context(), chartWidget(access.RangeDay, store.MetricCPUMax))
	require.NoError(t, err)
	assert.Empty(t, drawn.Spans, "the option is off")

	delete(unread.policy.Grants, access.ChartControl)

	drawn, err = unread.Chart(t.Context(), shading)
	require.NoError(t, err)
	assert.Empty(t, drawn.Spans, "the role may not see it")

	failing := fixtureOf(time.Minute)
	failing.charts.EXPECT().Control(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, errors.New("gone")).Once()

	_, err = builderFor(failing, auth.RoleViewer).Chart(t.Context(), shading)
	require.Error(t, err)
}

// TestLimitsOf covers the handoff temperatures a chart marks. Each one needs a
// series it limits. They come in the caller's unit. A limit that isn't set is
// left out. A chart without the option gets none. Neither does one of a server
// that isn't running.
func TestLimitsOf(t *testing.T) {
	t.Parallel()

	builder := builderFor(newFixture(t, auth.RoleViewer), auth.RoleViewer)
	unlimited := pagetest.Config()
	unlimited.Policy.HandoffInlet, unlimited.Policy.HandoffExhaust = 0, 60
	builder.deps.Configs = control.Configs{"r730xd": pagetest.Config(), "r720": unlimited}

	limited := func(server string, unit users.TemperatureUnit, metrics ...store.Metric) []chart.Limit {
		widget := chartWidget(access.RangeDay)
		widget.Server, widget.Options.HandoffLines = server, true

		series := make([]charts.SeriesInfo, 0, len(metrics))
		for _, metric := range metrics {
			series = append(series, charts.SeriesInfo{Metric: metric})
		}

		builder.preferences.Temperature = unit

		return builder.limitsOf(widget, series)
	}

	controlLimit := chart.Limit{Label: "Control limit", Unit: "°C", Value: 75}
	inletLimit := chart.Limit{Label: "Inlet limit", Unit: "°C", Value: 35}

	assert.Equal(t, []chart.Limit{controlLimit}, limited("r730xd", users.Celsius, store.MetricControlTemperature, store.MetricCPUMax))
	assert.Equal(t, []chart.Limit{controlLimit}, limited("r730xd", users.Celsius, store.MetricCPUTemperature))
	assert.Equal(t, []chart.Limit{controlLimit, inletLimit},
		limited("r730xd", users.Celsius, store.MetricInletTemperature, store.MetricCPUAverage))
	assert.Equal(t, []chart.Limit{{Label: "Inlet limit", Unit: "°F", Value: 95}},
		limited("r730xd", users.Fahrenheit, store.MetricInletTemperature))
	assert.Equal(t, []chart.Limit{{Label: "Exhaust limit", Unit: "°C", Value: 60}},
		limited("r720", users.Celsius, store.MetricInletTemperature, store.MetricExhaustTemperature))
	assert.Empty(t, limited("r730xd", users.Celsius, store.MetricPower), "power has no handoff temperature")
	assert.Empty(t, limited("missing", users.Celsius, store.MetricCPUMax), "the server isn't running")

	assert.Empty(t, builder.limitsOf(chartWidget(access.RangeDay), []charts.SeriesInfo{{Metric: store.MetricCPUMax}}),
		"the option is off")
}

// TestDue covers when a widget is drawn again. A full-width hour chart has
// 300 points of 12 s each. It is due once 12 s have passed. A viewer's week
// chart spans only the day their role may chart. Its points are five
// minutes apart. A widget never drawn is due. So is one without readings.
func TestDue(t *testing.T) {
	t.Parallel()

	builder := builderFor(newFixture(t, auth.RoleViewer), auth.RoleViewer)
	hour, week := chartWidget(access.RangeHour), chartWidget(access.RangeWeek)
	value := chartWidget(access.RangeHour)
	value.Type = dashboards.WidgetValue

	for _, tc := range []struct {
		widget *dashboards.Widget
		drawn  time.Time
		name   string
		due    bool
	}{
		{name: "hour soon", widget: hour, drawn: now.Add(-11 * time.Second), due: false},
		{name: "hour later", widget: hour, drawn: now.Add(-12 * time.Second), due: true},
		{name: "value soon", widget: value, drawn: now.Add(-11 * time.Second), due: false},
		{name: "week clamped soon", widget: week, drawn: now.Add(-299 * time.Second), due: false},
		{name: "week clamped later", widget: week, drawn: now.Add(-300 * time.Second), due: true},
		{name: "never drawn", widget: hour, drawn: time.Time{}, due: true},
		{name: "control", widget: &dashboards.Widget{ID: "c", Type: dashboards.WidgetControl, Width: 4}, drawn: now, due: true},
	} {
		assert.Equal(t, tc.due, builder.Due(tc.widget, tc.drawn), tc.name)
	}
}

// TestBuildNoLines covers a read that comes back with no lines. The widget
// says it has no readings rather than failing.
func TestBuildNoLines(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleViewer)
	builder := builderFor(h, auth.RoleViewer)
	catalog := []charts.SeriesInfo{{Server: "r730xd", Metric: store.MetricCPUMax, Unit: charts.UnitCelsius, ID: 7}}
	h.charts.EXPECT().Catalog(mock.Anything, "r730xd", mock.Anything).Return(catalog, nil).Once()
	h.charts.EXPECT().Read(mock.Anything, mock.Anything, mock.Anything).Return(charts.Result{}, nil).Twice()

	for _, kind := range []dashboards.WidgetType{dashboards.WidgetValue, dashboards.WidgetChart} {
		widget := chartWidget(access.RangeHour, store.MetricCPUMax)
		widget.Type = kind

		view, visible, err := builder.Build(t.Context(), widget)
		require.NoError(t, err)
		assert.True(t, visible)
		assert.Equal(t, noReadings, view.Empty, "%+v", kind)
	}
}

// TestBuildFailures covers widgets whose series or readings cannot be read.
func TestBuildFailures(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	builder := builderFor(h, auth.RoleAdmin)

	h.charts.EXPECT().Catalog(mock.Anything, "r730xd", mock.Anything).Return(nil, errors.New("gone")).Once()

	_, _, err := builder.Build(t.Context(), chartWidget(access.RangeDay, store.MetricPower))
	require.Error(t, err)

	h.charts.EXPECT().Catalog(mock.Anything, "r730xd", mock.Anything).
		Return([]charts.SeriesInfo{{Metric: store.MetricPower, ID: 1, Unit: charts.UnitWatts}}, nil).Once()
	h.charts.EXPECT().Read(mock.Anything, mock.Anything, mock.Anything).Return(charts.Result{}, errors.New("gone")).Once()

	_, _, err = builder.Build(t.Context(), chartWidget(access.RangeAll, store.MetricPower))
	require.Error(t, err)

	h.events.EXPECT().Events(mock.Anything, eventScan).Return(nil, errors.New("gone")).Once()

	_, _, err = builder.Build(t.Context(), &dashboards.Widget{ID: "e", Type: dashboards.WidgetEvents, Server: "r730xd"})
	require.Error(t, err)

	_, visible, err := builder.Build(t.Context(), &dashboards.Widget{ID: "x", Type: "map", Server: "r730xd"})
	require.NoError(t, err)
	assert.False(t, visible)
}

// TestBuildEvents covers the events widget. It lists a server's overrides in
// range. It names who set them only for a role that may see that. It is hidden
// from a role that may not see fan control.
func TestBuildEvents(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleViewer)
	h.events.EXPECT().Events(mock.Anything, eventScan).Return([]store.Event{
		{Time: now.Add(-time.Hour), Actor: "nick", Action: "override-set", Server: "r730xd", Detail: "fixed 40%"},
		{Time: now.Add(-2 * time.Hour), Actor: "nick", Action: "override-clear", Server: "r730xd"},
		{Time: now.Add(-time.Hour), Actor: "gpsu", Action: "start", Server: "r730xd"},
		{Time: now.Add(-time.Hour), Actor: "nick", Action: "override-set", Server: "r720"},
		{Time: now.Add(-48 * time.Hour), Actor: "nick", Action: "override-set", Server: "r730xd"},
	}, nil).Twice()

	widget := &dashboards.Widget{ID: "e", Type: dashboards.WidgetEvents, Server: "r730xd", Range: access.RangeDay}

	viewer := builderFor(h, auth.RoleViewer)
	view, visible, err := viewer.Build(t.Context(), widget)
	require.NoError(t, err)
	require.True(t, visible)
	require.Len(t, view.Events, 2)
	assert.Equal(t, "fixed 40%", view.Events[0].Detail)
	assert.Equal(t, "Wed 11:00", view.Events[0].Time)

	operator := builderFor(h, auth.RoleOperator)
	operator.preferences.Clock = users.Clock12
	view, _, err = operator.Build(t.Context(), widget)
	require.NoError(t, err)
	assert.Equal(t, "fixed 40% by nick", view.Events[0].Detail)
	assert.Equal(t, "Wed 11:00 AM", view.Events[0].Time)

	blind := builderFor(h, auth.RoleViewer)
	delete(blind.policy.Grants, access.ChartControl)
	_, visible, err = blind.Build(t.Context(), widget)
	require.NoError(t, err)
	assert.False(t, visible)
}

// TestBuildControl covers the fan control and server widgets' titles and
// states.
func TestBuildControl(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleViewer)
	builder := builderFor(h, auth.RoleViewer)

	for kind, title := range map[dashboards.WidgetType]string{
		dashboards.WidgetControl: "Fan control", dashboards.WidgetServer: "r730xd",
	} {
		view, visible, err := builder.Build(t.Context(), &dashboards.Widget{ID: "c", Type: kind, Server: "r730xd"})
		require.NoError(t, err)
		require.True(t, visible)
		assert.Equal(t, title, view.Title)
		require.NotNil(t, view.Control)
		assert.Equal(t, "Curve · 12%", view.Control.Label)
	}
}

// TestHelpers covers naming ranges, series, and titles.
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

// TestLabel covers a series named as charts name it. A series of one sensor
// adds the sensor's name. A sensor named after its metric is named once.
func TestLabel(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "CPU hottest", Label(&charts.SeriesInfo{Metric: store.MetricCPUMax}))
	assert.Equal(t, "CPU Temp 0x0E", Label(&charts.SeriesInfo{Metric: store.MetricCPUTemperature, Label: "Temp", Key: "0x0E"}))
	assert.Equal(t, "Inlet Temp 0x04",
		Label(&charts.SeriesInfo{Metric: store.MetricInletTemperature, Label: "Inlet Temp", Key: "0x04"}),
		"a sensor named after its metric is not named twice")
}

// TestValueOfAsOf covers the time a value is as of. A closed bucket gives its
// end. An open bucket would end in the future. The chart's end stands in for
// TestValueOfAsOf covers when a value gives its own time. A value from the
// chart's last step gives none, since the page says when it is from. That
// holds for a closed bucket and for an open one that would end in the
// future. An older value gives the end of its bucket.
func TestValueOfAsOf(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, time.October, 23, 1, 30, 0, 0, time.UTC)
	drawn := &chart.Chart{
		From: start, To: start.Add(4*time.Minute + 25*time.Second), Location: time.UTC, Step: time.Minute,
		Width: 600, Height: 200, Lines: []chart.Line{{
			Label: "Power", Unit: " W", Color: chart.ColorText, Dashed: false, Points: []chart.Point{
				{Time: start.Add(time.Minute), Min: 170, Avg: 171, Max: 172},
			},
		}},
	}

	assert.Equal(t, "As of 01:32", valueOf(drawn).Note, "the bucket ended over a step before the chart")
	assert.Nil(t, valueOf(drawn).Meter, "watts fill no meter")

	drawn.Lines[0].Points = append(drawn.Lines[0].Points, chart.Point{
		Time: start.Add(3 * time.Minute), Min: 170, Avg: 171, Max: 172,
	})
	assert.Empty(t, valueOf(drawn).Note, "a closed bucket ends at 01:34, within the last step")

	drawn.Lines[0].Points = append(drawn.Lines[0].Points, chart.Point{
		Time: start.Add(4 * time.Minute), Min: 168, Avg: 168, Max: 168,
	})
	assert.Empty(t, valueOf(drawn).Note, "the open bucket would end at 01:35")
	assert.Equal(t, "168", valueOf(drawn).Text)
}

// TestValueOfMeter covers a percentage's meter. It holds the latest value and
// stays within 0 to 100.
func TestValueOfMeter(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, time.October, 23, 1, 30, 0, 0, time.UTC)

	for avg, want := range map[float64]float64{12: 12, -3: 0, 140: 100} {
		drawn := &chart.Chart{
			From: start, To: start.Add(2 * time.Minute), Location: time.UTC, Step: time.Minute,
			Width: 600, Height: 200, Lines: []chart.Line{{
				Label: "Fan speed", Unit: "%", Color: chart.ColorFan, Dashed: true, Points: []chart.Point{
					{Time: start.Add(time.Minute), Min: avg, Avg: avg, Max: avg},
				},
			}},
		}

		meter := valueOf(drawn).Meter
		require.NotNil(t, meter, "%g", avg)
		assert.InDelta(t, want, *meter, 1e-9, "%g", avg)
	}
}
