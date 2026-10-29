// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/charts"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/revisions"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/server/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/widgets"
	widgetsMocks "github.com/nicholas-fedor/gpsu/internal/web/pages/widgets/mocks"
)

// fixture is the server page behind a harness. Mocks stand in for what it
// consumes.
type fixture struct {
	// page signs requests in and holds the frame.
	page *pagetest.Harness

	// overrides is the overrides.
	overrides *mocks.MockOverrides

	// charts is the history's series and readings.
	charts *widgetsMocks.MockCharts

	// curves are the servers' curves.
	curves *mocks.MockCurves
}

// configuredView returns r730xd running its configured curve. It has no
// revisions.
//
// Returns:
//   - revisions.View: the view.
func configuredView() revisions.View {
	configured := pagetest.Config().Policy.Curve

	return revisions.View{
		State: store.CurveState{Server: pagetest.Server}, Active: configured, Configured: configured, Revisions: nil,
	}
}

// newFixture returns the server page for a caller of a role. r730xd has no
// override. It runs its configured curve. Override forms offer the built-in
// presets.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *fixture: the fixture.
func newFixture(t *testing.T, role auth.Role) *fixture {
	t.Helper()

	return newFixtureWith(t, role, configuredView(), nil)
}

// newFixtureWith returns the server page for a caller of a role. r730xd runs
// the given curve. r730xd has no override. Override forms offer the built-in
// presets.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//   - running: the curve r730xd runs and its history.
//   - err: the error reading the curve, or nil.
//
// Returns:
//   - *fixture: the fixture.
func newFixtureWith(t *testing.T, role auth.Role, running revisions.View, err error) *fixture {
	t.Helper()

	overrides := mocks.NewMockOverrides(t)
	overrides.EXPECT().Get(pagetest.Server).Return(nil).Maybe()

	h := &fixture{
		page: pagetest.NewWith(t, role, overrides), overrides: overrides, charts: widgetsMocks.NewMockCharts(t),
		curves: mocks.NewMockCurves(t),
	}
	h.curves.EXPECT().Get(mock.Anything, pagetest.Server).Return(running, err).Maybe()

	choices := mocks.NewMockDefaults(t)
	choices.EXPECT().Overrides(mock.Anything).Return(defaults.Builtin().Overrides, nil).Maybe()

	New(Deps{
		Frame: h.page.Frame, Overrides: overrides, Defaults: choices, Curves: h.curves, Live: h.page.Hub,
		Configs: h.page.Configs,
		Widgets: widgets.Deps{Frame: h.page.Frame, Charts: h.charts, Events: nil},
	}).Register(h.page.Router())

	return h
}

// get requests a page.
//
// Parameters:
//   - t: the test.
//   - target: the path.
//
// Returns:
//   - int: the status code.
//   - string: the page.
func (h *fixture) get(t *testing.T, target string) (int, string) {
	t.Helper()

	reply := h.page.Get(t, target)

	return reply.Status, reply.Body
}

// TestServerPage covers a server's page. It shows who controls the fans and
// the readings with their hand-off limits. It also shows the curve, the
// limits, and the history. An unknown server is refused.
func TestServerPage(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleViewer)
	h.page.Hub.Record("r730xd", &control.Sample{
		Time: time.Unix(2000, 0), Mode: control.ModeManual, Power: &dcmi.PowerReading{Current: 112},
		Command:  control.Command{Mode: control.ModeManual, Percent: 11, Send: true},
		Decision: control.Decision{ControlTemp: 56, Percent: 11},
		Readings: control.Readings{CPUs: []float64{40}, Inlet: 22, HasInlet: true},
		Temperatures: []control.Temperature{
			{Name: "Temp", Role: control.RoleCPU, Celsius: 40, Number: 0x0e},
			{Name: "Inlet Temp", Role: control.RoleInlet, Celsius: 22, Number: 0x04},
		},
		Fans: []control.Fan{{Name: "Fan1", RPM: 5880}},
	})

	catalog := []charts.SeriesInfo{{Server: "r730xd", Metric: store.MetricCPUMax, Unit: charts.UnitCelsius, ID: 3}}
	h.charts.EXPECT().Catalog(mock.Anything, "r730xd", mock.Anything).Return(catalog, nil)
	h.charts.EXPECT().Read(mock.Anything, mock.Anything, mock.Anything).Return(charts.Result{
		From: time.Unix(0, 0), To: time.Unix(3600, 0), StepSeconds: 60,
		Lines: []charts.Line{{Series: catalog[0], Buckets: []store.Bucket{{Time: time.Unix(60, 0), Avg: 40}}}},
	}, nil)

	code, body := h.get(t, "/servers/r730xd?range=6h")
	require.Equal(t, http.StatusOK, code)

	for _, want := range []string{
		"<title>r730xd · gpsu</title>", "Curve · 11%", "Fans run between 10% and 100%. They reach 100% at 75\u00a0°C.",
		"Control temperature", "CPU · Temp 0x0E", "Inlet", "Limit 35\u00a0°C", "5880 rpm average", "112",
		"now 56\u00a0°C → 11%", "Policy and limits", "Maximum slowdown per minute", "Exhaust limit", `href="?range=6h"`,
		`aria-current="page">6h`, "CPU hottest", "Hand off to iDRAC", "Never", "Hysteresis", "Anticipation", "Inlet hold",
	} {
		assert.Contains(t, body, want)
	}

	assert.NotContains(t, body, `href="?range=7d"`, "viewers may not chart a week")

	code, _ = h.get(t, "/servers/r720")
	assert.Equal(t, http.StatusNotFound, code)
}

// TestServerPageWithoutHistory covers a role that may not chart readings. The
// page still shows who controls the fans. It shows no history. An unknown range
// falls back to the default.
func TestServerPageWithoutHistory(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleViewer)
	delete(h.page.Caller.Access.Grants, access.ChartReadings)

	code, body := h.get(t, "/servers/r730xd?range=bogus")
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "No readings yet.")
	assert.Contains(t, body, "Curve · 12%")
	assert.Contains(t, body, `aria-current="page">24h`, "an unknown range falls back to the default")
}

// TestServerHelpers covers the gauges and the fan note. Temperatures and
// tiles follow a Fahrenheit preference. A role that may not chart the
// default range gets the last hour.
func TestServerHelpers(t *testing.T) {
	t.Parallel()

	assert.Nil(t, gaugeOf(40, 0))
	assert.InDelta(t, 100, gaugeOf(200, 75).Fill, 1e-9)
	assert.InDelta(t, 100/1.15, gaugeOf(40, 75).Mark, 1e-9)
	assert.Empty(t, fanNote(nil))

	preferences := users.DefaultPreferences()
	preferences.Temperature = users.Fahrenheit

	config := pagetest.Config()
	tiles := Tiles(&config, nil, &preferences)
	require.NotEmpty(t, tiles)
	assert.Equal(t, "°F", tiles[0].Unit, "tiles follow the caller's unit")

	view := frame.Page{Preferences: preferences, Caller: users.Caller{Access: access.DefaultPolicy(auth.RoleViewer)}}
	view.Preferences.DefaultRange = access.RangeWeek
	assert.Equal(t, access.RangeHour, HistoryRange(view.Caller.Access, &view.Preferences, ""),
		"a week is past a viewer's limit")
}

// TestTrialOf covers how a trial reads on the server's settings card. One
// that doesn't run says only that. A running one adds its settings.
func TestTrialOf(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "Disabled", trialOf("", "30m"))
	assert.Equal(t, "Disabled", trialOf(control.TrialOff, "30m"))
	assert.Equal(t, "Record only · 30m", trialOf(control.TrialRecord, "30m"))
	assert.Equal(t, "Alternate · 4 points", trialOf(control.TrialAlternate, "4 points"))
}

// TestHandoffAfterOf covers how the time at the maximum before a handoff
// reads.
func TestHandoffAfterOf(t *testing.T) {
	t.Parallel()

	limits := &control.Limits{MaxPercent: 90}
	assert.Equal(t, "Right away", handoffAfterOf(limits))

	limits.HandoffAfter = time.Minute
	assert.Equal(t, "After 1 minute at maximum", handoffAfterOf(limits))

	limits.HandoffAfter = 90 * time.Second
	assert.Equal(t, "After 90 seconds at maximum", handoffAfterOf(limits))

	limits.MaxPercent = 100
	assert.Equal(t, "Never", handoffAfterOf(limits))
}

// TestDifference covers a temperature difference in Fahrenheit. It scales
// without the offset.
func TestDifference(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "1.8\u00a0°F", difference(1, "°F", func(celsius float64) float64 { return celsius*9/5 + 32 }))
}
