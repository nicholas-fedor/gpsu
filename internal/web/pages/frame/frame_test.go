// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package frame

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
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
	"github.com/nicholas-fedor/gpsu/internal/users"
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

	shared := New(Deps{
		Users: people, Overrides: overrides, Live: live.New([]live.Server{{Name: "r730xd"}}),
		Configs: map[string]control.Config{"r730xd": {Name: "r730xd"}},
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

// TestPage covers the shell around a page. The system theme follows the
// device and any other theme is the user's. The sidebar lists each server. A
// failure to read the preferences is answered.
func TestPage(t *testing.T) {
	t.Parallel()

	for theme, want := range map[users.Theme]string{users.ThemeSystem: "", users.ThemeDark: `data-theme="dark"`} {
		preferences := users.DefaultPreferences()
		preferences.Theme = theme

		code, body := serve(t, &preferences, "/overview")
		require.Equal(t, http.StatusOK, code)
		assert.Contains(t, body, "<p>content</p>")
		assert.Contains(t, body, `href="/servers/r730xd"`)

		if want == "" {
			assert.NotContains(t, body, "data-theme", "%+v", theme)
		} else {
			assert.Contains(t, body, want, "%+v", theme)
		}
	}

	code, _ := serve(t, nil, "/overview")
	assert.Equal(t, http.StatusInternalServerError, code)
}

// TestPageLive covers the live bar. A page follows the stream. A server's
// page also asks for its tiles. A paused page offers to resume.
func TestPageLive(t *testing.T) {
	t.Parallel()

	preferences := users.DefaultPreferences()

	_, body := serve(t, &preferences, "/r730xd")
	assert.Contains(t, body, `hx-sse:connect="/live?server=r730xd"`)
	assert.Contains(t, body, `href="/r730xd?live=off"`)

	_, body = serve(t, &preferences, "/overview")
	assert.Contains(t, body, `hx-sse:connect="/live"`)

	_, body = serve(t, &preferences, "/r730xd?live=off")
	assert.NotContains(t, body, "hx-sse:connect")
	assert.Contains(t, body, "Paused")
	assert.Contains(t, body, `href="/r730xd" class="hover:text-text">Resume`)
}

// TestAsOf covers when readings are from, in the caller's time zone.
func TestAsOf(t *testing.T) {
	t.Parallel()

	preferences := users.DefaultPreferences()
	preferences.TimeZone = "UTC"

	assert.Equal(t, "As of 14:30:05", AsOf(time.Date(2026, time.October, 21, 14, 30, 5, 0, time.UTC), &preferences))
}
