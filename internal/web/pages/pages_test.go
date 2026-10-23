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
	"github.com/nicholas-fedor/gpsu/internal/charts"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/revisions"
	"github.com/nicholas-fedor/gpsu/internal/theme"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/mocks"
	overviewMocks "github.com/nicholas-fedor/gpsu/internal/web/pages/overview/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	serverMocks "github.com/nicholas-fedor/gpsu/internal/web/pages/server/mocks"
	widgetsMocks "github.com/nicholas-fedor/gpsu/internal/web/pages/widgets/mocks"
)

// codeOf requests a path and returns the status code.
//
// Parameters:
//   - t: the test.
//   - app: the app.
//   - target: the path.
//
// Returns:
//   - int: the status code.
func codeOf(t *testing.T, app *fiber.App, target string) int {
	t.Helper()

	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)

	response, err := app.Test(request, fiber.TestConfig{Timeout: 10 * time.Second})
	require.NoError(t, err)

	defer response.Body.Close()

	_, err = io.ReadAll(response.Body)
	require.NoError(t, err)

	return response.StatusCode
}

// TestRegister covers every page package mounted behind the guards it was
// given. Every page answers. So does the live stream. A guard that refuses
// stops every page.
func TestRegister(t *testing.T) {
	t.Parallel()

	people := mocks.NewMockUsers(t)
	people.EXPECT().Preferences(mock.Anything, "viewer").Return(users.DefaultPreferences(), nil)
	people.EXPECT().Get(mock.Anything, "viewer").Return(users.User{Name: "Sam", Role: auth.RoleViewer}, nil)
	people.EXPECT().Logins(mock.Anything, "viewer").Return(nil, nil)
	people.EXPECT().Tokens(mock.Anything, "viewer").Return(nil, nil)

	builtIn := dashboards.Dashboard{ID: dashboards.DefaultID, Name: "Overview", Layout: dashboards.Layout{}}
	boards := overviewMocks.NewMockDashboards(t)
	boards.EXPECT().List(mock.Anything, mock.Anything).Return([]dashboards.Dashboard{builtIn}, nil)
	boards.EXPECT().Get(mock.Anything, mock.Anything, mock.Anything).Return(builtIn, nil)

	series := widgetsMocks.NewMockCharts(t)
	series.EXPECT().Catalog(mock.Anything, pagetest.Server, mock.Anything).Return([]charts.SeriesInfo{}, nil)

	overrides := serverMocks.NewMockOverrides(t)
	overrides.EXPECT().Get(pagetest.Server).Return(nil)

	choices := mocks.NewMockDefaults(t)
	choices.EXPECT().Overrides(mock.Anything).Return(defaults.Builtin(24*time.Hour).Overrides, nil)

	running := mocks.NewMockCurves(t)
	running.EXPECT().Get(mock.Anything, pagetest.Server).Return(revisions.View{
		Active: pagetest.Config().Policy.Curve, Configured: pagetest.Config().Policy.Curve,
	}, nil)

	themes := mocks.NewMockThemes(t)
	themes.EXPECT().Pick(mock.Anything, mock.Anything).Return(pagetest.Selection(), nil)
	themes.EXPECT().Catalog(mock.Anything).Return(nil, nil)
	themes.EXPECT().Defaults(mock.Anything).Return(theme.DefaultChoice(), nil)

	hub := live.New([]live.Server{{Name: pagetest.Server, IntervalSeconds: 10}})
	deps := Deps{
		Users: people, Access: mocks.NewMockAccess(t), Status: mocks.NewMockStatus(t), Dashboards: boards, Charts: series, History: mocks.NewMockHistory(t), Overrides: overrides,
		Live: hub, Configs: map[string]control.Config{pagetest.Server: pagetest.Config()}, Defaults: choices,
		Curves: running, Themes: themes,
	}
	caller := users.Caller{
		Access: access.DefaultPolicy(auth.RoleViewer), Via: users.ViaBrowser, LoginID: "login", TokenID: "",
		User: users.User{Subject: "viewer", Name: "Sam", Role: auth.RoleViewer}, ReadOnly: false,
	}

	app := fiber.New()
	New(&deps).Register(app, func(c fiber.Ctx) error {
		authz.SetCaller(c, &caller)

		return c.Next()
	})

	assert.Equal(t, http.StatusOK, codeOf(t, app, "/"))
	assert.Equal(t, http.StatusOK, codeOf(t, app, "/dashboards/default"))
	assert.Equal(t, http.StatusOK, codeOf(t, app, "/servers/"+pagetest.Server))
	assert.Equal(t, http.StatusOK, codeOf(t, app, "/account"))
	assert.Equal(t, http.StatusForbidden, codeOf(t, app, "/users"), "only admins manage users")
	assert.Equal(t, http.StatusForbidden, codeOf(t, app, "/status"), "only admins see the status")
	assert.Equal(t, http.StatusForbidden, codeOf(t, app, "/settings"), "only admins change settings")

	hub.Close()
	assert.Equal(t, http.StatusOK, codeOf(t, app, "/live"), "the stream ends at once when the live state is closed")

	refused := fiber.New()
	New(&deps).Register(refused, func(fiber.Ctx) error { return fiber.ErrUnauthorized })

	for _, target := range []string{"/", "/servers/" + pagetest.Server, "/live", "/account"} {
		assert.Equal(t, http.StatusUnauthorized, codeOf(t, refused, target), target)
	}
}
