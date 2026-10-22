// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package pages

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/mocks"
)

// harness is the pages behind a stand-in for the web server's sign-in, over
// mocks of everything they consume.
type harness struct {
	// app serves the pages.
	app *fiber.App

	// users is the users.
	users *mocks.MockUsers

	// boards is the dashboards.
	boards *mocks.MockDashboards

	// charts is the series and readings.
	charts *mocks.MockCharts

	// events is the audit log.
	events *mocks.MockEvents

	// overrides is the overrides.
	overrides *mocks.MockOverrides

	// hub is the live state, of one server.
	hub *live.Hub

	// caller is who every request comes from.
	caller users.Caller
}

// testConfig is r730xd's configuration. Its three-point curve hands off at
// 75 °C. It also hands off when the inlet reaches 35 °C or the exhaust 65 °C.
//
// Returns:
//   - control.Config: the configuration.
func testConfig() control.Config {
	return control.Config{
		Name: "r730xd",
		Policy: control.Policy{
			Aggregate: control.AggregateMax, Curve: curve.Curve{
				{Temp: 50, Percent: 10},
				{Temp: 60, Percent: 20},
				{Temp: 74, Percent: 85},
			},
			HandoffControlTemp: 75, HandoffInlet: 35, HandoffExhaust: 65,
		},
		Limits:   control.Limits{MinPercent: 10, MaxPercent: 100, MaxStepDown: 5},
		Interval: 10 * time.Second,
	}
}

// newHarness returns the pages for a caller of a role with the default
// preferences. The latest sample for r730xd is a curve at 12%.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *harness: the harness.
func newHarness(t *testing.T, role auth.Role) *harness {
	t.Helper()

	h := &harness{
		app: fiber.New(), users: mocks.NewMockUsers(t), boards: mocks.NewMockDashboards(t),
		charts: mocks.NewMockCharts(t), events: mocks.NewMockEvents(t), overrides: mocks.NewMockOverrides(t),
		hub: live.New([]live.Server{{Name: "r730xd", IntervalSeconds: 10}}),
		caller: users.Caller{
			Access: access.DefaultPolicy(role), Via: users.ViaBrowser, LoginID: "login", TokenID: "",
			User: users.User{Subject: string(role), Name: "Sam", Role: role}, ReadOnly: false,
		},
	}

	h.hub.Record("r730xd", &control.Sample{
		Time: time.Unix(1000, 0), Mode: control.ModeManual,
		Command: control.Command{Reason: "", Mode: control.ModeManual, Percent: 12, Send: true},
	})
	h.users.EXPECT().Preferences(mock.Anything, string(role)).Return(users.DefaultPreferences(), nil).Maybe()
	h.overrides.EXPECT().Get("r730xd").Return(nil).Maybe()

	New(Deps{
		Users: h.users, Dashboards: h.boards, Charts: h.charts, History: h.events, Overrides: h.overrides,
		Live: h.hub, Configs: map[string]control.Config{"r730xd": testConfig()},
	}).Register(h.app, func(c fiber.Ctx) error {
		authz.SetCaller(c, &h.caller)

		return c.Next()
	})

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
func (h *harness) get(t *testing.T, target string) (int, string) {
	t.Helper()

	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)

	response, err := h.app.Test(request, fiber.TestConfig{Timeout: 10 * time.Second})
	require.NoError(t, err)

	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	return response.StatusCode, string(body)
}

// TestRegister covers the pages' routes, each behind the guards it was
// given.
func TestRegister(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)
	builtIn := dashboards.Dashboard{ID: dashboards.DefaultID, Name: "Overview", Layout: dashboards.Layout{}}
	h.boards.EXPECT().List(mock.Anything, mock.Anything).Return([]dashboards.Dashboard{builtIn}, nil)
	h.boards.EXPECT().Get(mock.Anything, mock.Anything, mock.Anything).Return(builtIn, nil)

	for _, target := range []string{"/", "/dashboards/default"} {
		code, body := h.get(t, target)
		assert.Equal(t, http.StatusOK, code, target)
		assert.Contains(t, body, "<title>Overview · gpsu</title>", target)
	}

	refused := fiber.New()
	New(Deps{}).Register(refused, func(fiber.Ctx) error { return fiber.ErrUnauthorized })

	response, err := refused.Test(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody))
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
}
