// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package pages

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
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
)

// TestServerPage covers a server's page. It shows who controls the fans and
// the readings with their hand-off limits. It also shows the curve, the
// limits, and the history. An unknown server is refused.
func TestServerPage(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)
	h.hub.Record("r730xd", &control.Sample{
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
		"<title>r730xd · gpsu</title>", "Curve · 11%", "Speed stays within 10–100%, and 75 °C hands off to the iDRAC.",
		"Control temperature", "CPU · Temp 0x0E", "Inlet", "Hand off at 35 °C", "5880 rpm average", "112",
		"now 56 °C → 11%", "Policy and limits", "Step down per tick", "Hand off at exhaust", `href="?range=6h"`,
		`aria-current="page">6h`, "CPU hottest",
	} {
		assert.Contains(t, body, want)
	}

	assert.NotContains(t, body, `href="?range=7d"`, "viewers may not chart a week")

	code, _ = h.get(t, "/servers/r720")
	assert.Equal(t, http.StatusNotFound, code)
}

// TestServerPageWithoutHistory covers a role that may not chart readings. The
// page still shows who controls the fans, but without a history. An unknown
// range falls back to the default.
func TestServerPageWithoutHistory(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)
	delete(h.caller.Access.Grants, access.ChartReadings)

	code, body := h.get(t, "/servers/r730xd?range=bogus")
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "No readings yet.")
	assert.Contains(t, body, "Curve · 12%")
	assert.Contains(t, body, `aria-current="page">24h`, "an unknown range falls back to the default")
}

// TestServerHelpers covers the gauges, the fan note, and Fahrenheit. It also
// covers the history range for a role that may not chart the default.
func TestServerHelpers(t *testing.T) {
	t.Parallel()

	assert.Nil(t, gaugeOf(40, 0))
	assert.InDelta(t, 100, gaugeOf(200, 75).Fill, 1e-9)
	assert.InDelta(t, 100/1.15, gaugeOf(40, 75).Mark, 1e-9)
	assert.Empty(t, fanNote(nil))

	preferences := users.DefaultPreferences()
	preferences.Temperature = users.Fahrenheit
	degrees, convert := temperatureUnit(preferences)
	assert.Equal(t, "167 °F", temperature(75, degrees, convert))

	view := page{preferences: preferences, caller: users.Caller{Access: access.DefaultPolicy(auth.RoleViewer)}}
	view.preferences.DefaultRange = access.RangeWeek
	assert.Equal(t, access.RangeHour, (&Pages{}).historyRange(&view, ""), "a week is past a viewer's limit")
}
