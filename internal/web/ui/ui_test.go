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

// TestAssets covers the embedded files: each served under a name with a
// hash of its contents and its media type, and an unknown one never served.
func TestAssets(t *testing.T) {
	t.Parallel()

	for name, contentType := range map[string]string{
		"app.css":       "text/css; charset=utf-8",
		"htmx.min.js":   "text/javascript; charset=utf-8",
		"hx-sse.min.js": "text/javascript; charset=utf-8",
		"favicon.svg":   "image/svg+xml",
	} {
		served := AssetPath(name)
		assert.Regexp(t, `^/static/[a-z.-]+\.[0-9a-f]{12}\.[a-z0-9]+$`, served, name)

		asset, ok := LookupAsset(served)
		require.True(t, ok, name)
		assert.Equal(t, contentType, asset.ContentType, name)
		assert.NotEmpty(t, asset.Body, name)
	}

	missing := AssetPath("nothing.css")
	assert.Equal(t, "/static/missing/nothing.css", missing)

	_, ok := LookupAsset(missing)
	assert.False(t, ok)

	_, ok = LookupAsset("/static/app.css")
	assert.False(t, ok, "only the hashed name is served")
}

// TestPage covers the page shell: the theme, the hashed assets, the servers
// with the active one marked, the sign-out form, and the admin pages shown
// only to admins.
func TestPage(t *testing.T) {
	t.Parallel()

	admin := render(t, Page(shellFor(auth.RoleAdmin)))

	assert.Contains(t, admin, `data-theme="dark"`)
	assert.Contains(t, admin, `<title>Overview · gpsu</title>`)
	assert.Contains(t, admin, AssetPath("app.css"))
	assert.Contains(t, admin, AssetPath("htmx.min.js"))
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
