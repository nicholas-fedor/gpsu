// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package frame

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/theme"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/version"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame/mocks"
)

// serve draws a page through the frame and returns it.
//
// Parameters:
//   - t: the test.
//   - preferences: the caller's preferences, or nil when reading them fails.
//   - target: the page's path.
//
// Returns:
//   - int: the status code.
//   - string: the page.
func serve(t *testing.T, preferences *users.Preferences, target string) (int, string) {
	t.Helper()

	people := mocks.NewMockUsers(t)
	if preferences == nil {
		people.EXPECT().Preferences(mock.Anything, "sam").Return(users.Preferences{}, errors.New("database gone"))
	} else {
		people.EXPECT().Preferences(mock.Anything, "sam").Return(*preferences, nil)
	}

	overrides := mocks.NewMockOverrides(t)
	overrides.EXPECT().Get("r730xd").Return(nil).Maybe()

	themes := mocks.NewMockThemes(t)
	themes.EXPECT().Pick(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, choice theme.Choice) (theme.Selection, error) {
			light, _ := theme.BuiltinTheme("github-light")
			dark, _ := theme.BuiltinTheme("dracula")
			mode := choice.Mode
			if mode == "" {
				mode = theme.ModeSystem
			}

			return theme.Selection{
				Light: &theme.Entry{Theme: light, Hash: "l1"}, Dark: &theme.Entry{Theme: dark, Hash: "d1"}, Mode: mode,
			}, nil
		},
	).Maybe()

	shared := New(Deps{
		Users: people, Overrides: overrides, Themes: themes, Live: live.New([]live.Server{{Name: "r730xd"}}, func(string) bool { return false }),
		Configs: control.Configs{"r730xd": {Name: "r730xd"}},
	})
	caller := users.Caller{
		Access: access.DefaultPolicy(auth.RoleViewer), Via: users.ViaBrowser, LoginID: "login", TokenID: "",
		User: users.User{Subject: "sam", Name: "Sam", Role: auth.RoleViewer}, ReadOnly: false,
	}

	app := fiber.New()
	NewRouter(app, func(c fiber.Ctx) error {
		authz.SetCaller(c, &caller)

		return c.Next()
	}).Get("/*", func(c fiber.Ctx) error {
		view, err := shared.Page(c, "Page", c.Params("*"))
		if err != nil {
			return err
		}

		return Render(c, view.Shell, templ.Raw("<p>content</p>"))
	})

	response, err := app.Test(httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody))
	require.NoError(t, err)

	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	return response.StatusCode, string(body)
}

// TestPage covers the shell around a page. The system mode links both of
// the user's themes, each under its media query. A dark mode links only the
// dark theme and marks the page dark. The sidebar lists each server. The
// tab's icon is plain while no server needs attention. A failure to read the
// preferences is answered.
func TestPage(t *testing.T) {
	t.Parallel()

	preferences := users.DefaultPreferences()

	code, body := serve(t, &preferences, "/overview")
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "<p>content</p>")
	assert.Contains(t, body, `href="/servers/r730xd"`)
	assert.Regexp(t, `<link rel="icon" type="image/svg\+xml" href="/static/favicon\.[0-9a-f]+\.svg" data-favicon>`, body,
		"a fleet that needs no attention gets the plain icon")
	assert.NotContains(t, body, "data-theme")
	assert.Contains(t, body, `href="/themes/github-light.css?v=l1" media="(prefers-color-scheme: light)"`)
	assert.Contains(t, body, `href="/themes/dracula.css?v=d1" media="(prefers-color-scheme: dark)"`)

	preferences.Mode = theme.ModeDark

	_, body = serve(t, &preferences, "/overview")
	assert.Contains(t, body, `data-theme="dark"`)
	assert.Contains(t, body, `<link rel="stylesheet" href="/themes/dracula.css?v=d1">`)
	assert.NotContains(t, body, "github-light")

	code, _ = serve(t, nil, "/overview")
	assert.Equal(t, http.StatusInternalServerError, code)
}

// TestPageLive covers the live bar. A page follows the stream and names the
// build that drew it. A server's page also asks for its tiles. A paused page
// offers to resume.
func TestPageLive(t *testing.T) {
	t.Parallel()

	preferences := users.DefaultPreferences()

	_, body := serve(t, &preferences, "/r730xd")
	assert.Contains(t, body, `hx-sse:connect="/live?build=`+url.QueryEscape(version.Build())+`&amp;server=r730xd"`)
	assert.Contains(t, body, `href="/r730xd?live=off"`)

	_, body = serve(t, &preferences, "/overview")
	assert.Contains(t, body, `hx-sse:connect="/live?build=`+url.QueryEscape(version.Build())+`"`)

	_, body = serve(t, &preferences, "/r730xd?live=off")
	assert.NotContains(t, body, "hx-sse:connect")
	assert.Contains(t, body, "Paused")
	assert.Regexp(t, `href="/r730xd" class="[^"]*">Resume`, body)
}

// TestAsOf covers when readings are from in the caller's time zone.
func TestAsOf(t *testing.T) {
	t.Parallel()

	preferences := users.DefaultPreferences()
	preferences.TimeZone = "UTC"

	assert.Equal(t, "14:30:05", AsOf(time.Date(2026, time.October, 21, 14, 30, 5, 0, time.UTC), &preferences))
}

// TestTemperature covers a temperature in the viewer's unit. The unit never
// wraps away from the number.
func TestTemperature(t *testing.T) {
	t.Parallel()

	preferences := users.DefaultPreferences()
	preferences.Temperature = users.Fahrenheit
	degrees, convert := preferences.Degrees()

	assert.Equal(t, "167\u00a0°F", Temperature(75, degrees, convert))
}
