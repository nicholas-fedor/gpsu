// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/web/assets"
)

// render renders a component to a string.
//
// Parameters:
//   - t: the test.
//   - component: the component.
//
// Returns:
//   - string: the HTML.
func render(t *testing.T, component templ.Component) string {
	t.Helper()

	var html strings.Builder

	require.NoError(t, component.Render(t.Context(), &html))

	return html.String()
}

// shellFor returns a shell of one server for a role.
//
// Parameters:
//   - role: the signed-in user's role.
//
// Returns:
//   - Shell: the shell.
func shellFor(role auth.Role) Shell {
	return Shell{
		Title: "Overview", Version: "v0.4.0", Theme: "dark", Active: "r730xd", UserName: "Sam Reyes",
		CSRFToken: "token", Role: role,
		Servers: []NavServer{{Name: "r730xd", Status: "11%", Tone: ToneNormal}, {Name: "r720", Status: "iDRAC", Tone: ToneWarn}},
	}
}

// TestPage covers the page shell: the theme, the hashed assets, the servers
// with the active one marked, the sign-out form, and the admin pages shown
// only to admins.
func TestPage(t *testing.T) {
	t.Parallel()

	admin := render(t, Page(shellFor(auth.RoleAdmin)))

	assert.Contains(t, admin, `data-theme="dark"`)
	assert.Contains(t, admin, `<title>Overview · gpsu</title>`)
	assert.Contains(t, admin, assets.Path("app.css"))
	assert.Contains(t, admin, assets.Path("htmx.min.js"))
	assert.Contains(t, admin, `href="/servers/r720"`)
	assert.Contains(t, admin, `aria-current="page"`)
	assert.Contains(t, admin, `name="_csrf" value="token"`)
	assert.Contains(t, admin, `hx-headers:inherited="{&#34;X-Csrf-Token&#34;:&#34;token&#34;}"`)
	assert.Less(t, strings.Index(admin, `name="htmx-config"`), strings.Index(admin, "htmx.min"),
		"htmx reads its configuration as it loads")
	assert.Contains(t, admin, `href="/settings"`)
	assert.Contains(t, admin, ">Admin<")

	viewer := shellFor(auth.RoleViewer)
	viewer.Theme = ""

	page := render(t, Page(viewer))
	assert.NotContains(t, page, "data-theme")
	assert.NotContains(t, page, `href="/settings"`)
	assert.Contains(t, page, ">Viewer<")
}

// TestPageChildren covers a page's content rendered inside the shell.
func TestPageChildren(t *testing.T) {
	t.Parallel()

	content := templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, "<p>content</p>")

		return err
	})

	var html strings.Builder

	require.NoError(t, Page(shellFor(auth.RoleViewer)).Render(templ.WithChildren(t.Context(), content), &html))
	assert.Contains(t, html.String(), "<main")
	assert.Contains(t, html.String(), "<p>content</p>")
	assert.Empty(t, roleName(""))
}

// TestNavStatus covers a server's sidebar entry: its name, its status, and
// its tone's dot.
func TestNavStatus(t *testing.T) {
	t.Parallel()

	html := render(t, NavStatus(NavServer{Name: "r730xd", Status: "iDRAC", Tone: ToneWarn}))
	assert.Contains(t, html, "r730xd")
	assert.Contains(t, html, ">iDRAC<")
	assert.Contains(t, html, dotClass(ToneWarn))
}

// TestLiveBar covers the live bar: following the stream while live, a way
// to resume while paused, and nothing on a page without live updates.
func TestLiveBar(t *testing.T) {
	t.Parallel()

	live := shellFor(auth.RoleViewer)
	live.Stream, live.Pause, live.AsOf = "/servers/r730xd/live", "/servers/r730xd?paused=1", "12:00:05"

	html := render(t, liveBar(live))
	assert.Contains(t, html, `hx-sse:connect="/servers/r730xd/live"`)
	assert.Contains(t, html, `data-as-of`)
	assert.Contains(t, html, "12:00:05")
	assert.Contains(t, html, `href="/servers/r730xd?paused=1"`)
	assert.NotContains(t, html, "Resume")

	paused := shellFor(auth.RoleViewer)
	paused.Resume, paused.AsOf = "/servers/r730xd", "12:00:05"

	html = render(t, liveBar(paused))
	assert.Contains(t, html, "Paused")
	assert.Contains(t, html, `href="/servers/r730xd"`)
	assert.NotContains(t, html, "hx-sse:connect", "a paused page follows no stream")
	assert.NotContains(t, html, "data-as-of", "live updates leave a paused page alone")

	assert.Empty(t, render(t, liveBar(shellFor(auth.RoleViewer))))
}
