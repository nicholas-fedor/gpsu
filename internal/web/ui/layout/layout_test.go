// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package layout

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
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// shellFor returns a shell of one server for a role.
//
// Parameters:
//   - role: the signed-in user's role.
//
// Returns:
//   - Shell: the shell.
func shellFor(role auth.Role) Shell {
	return Shell{
		Title: "Overview", Version: "v0.4.0", Active: "r730xd", UserName: "Sam Reyes",
		CSRFToken: "token", Role: role,
		Servers: []NavServer{
			{Name: "r730xd", Status: "11%", Attention: ui.ToneNormal}, {Name: "r720", Status: "iDRAC", Attention: ui.ToneWarn},
		},
	}
}

// TestPage covers the page frame with its theme and hashed assets. The
// active server is marked in the sidebar. The sign-out form carries the CSRF
// token. Only admins see the admin pages.
func TestPage(t *testing.T) {
	t.Parallel()

	dark := WithThemes(t.Context(), Themes{Scheme: "dark", Sheets: []Stylesheet{{Href: "/themes/nord.css?v=1", Media: ""}}})
	admin := uitest.RenderIn(dark, t, Page(shellFor(auth.RoleAdmin)))

	assert.Contains(t, admin, `data-theme="dark"`)
	assert.Contains(t, admin, `<link rel="stylesheet" href="/themes/nord.css?v=1">`)
	assert.Less(t, strings.Index(admin, assets.Path("app.css")), strings.Index(admin, "nord.css"),
		"a theme loads after the built-in stylesheet")
	assert.Contains(t, admin, `<title>Overview · gpsu</title>`)
	assert.Contains(t, admin, assets.Path("app.css"))
	assert.Contains(t, admin, `<script src="`+assets.Path("htmx.min.js")+`"></script>`,
		"a deferred htmx can start before its SSE extension registers")
	assert.Contains(t, admin, `<script src="`+assets.Path("hx-sse.min.js")+`" defer></script>`)
	assert.Contains(t, admin, `href="/servers/r720"`)
	assert.Contains(t, admin, `aria-current="page"`)
	assert.Contains(t, admin, `name="_csrf" value="token"`)
	assert.Contains(t, admin, `hx-headers:inherited="{&#34;X-Csrf-Token&#34;:&#34;token&#34;}"`)
	assert.Less(t, strings.Index(admin, `name="htmx-config"`), strings.Index(admin, "htmx.min"),
		"htmx reads its configuration as it loads")
	assert.Contains(t, admin, `href="/settings"`)
	assert.Contains(t, admin, ">Admin<")

	viewer := shellFor(auth.RoleViewer)

	page := uitest.Render(t, Page(viewer))
	assert.NotContains(t, page, "data-theme")
	assert.NotContains(t, page, `href="/settings"`)
	assert.Contains(t, page, ">Viewer<")
}

// TestSidebarServers covers the sidebar's servers. Their heading opens the
// Servers page. The list scrolls on its own so the pages below
// it stay in view. On the Servers page the heading is the current entry.
func TestSidebarServers(t *testing.T) {
	t.Parallel()

	shell := shellFor(auth.RoleAdmin)
	html := uitest.Render(t, Page(shell))

	assert.Regexp(t, `href="/servers" class="[^"]*text-nav-text-muted"[^>]*>Servers</a>`, html)
	assert.Contains(t, html, `class="flex min-h-0 flex-col gap-1 overflow-y-auto`)
	assert.Less(t, strings.Index(html, `href="/servers/r720"`), strings.Index(html, `href="/users"`),
		"the admin pages follow the list")

	shell.Active = "servers"
	assert.Regexp(t, `href="/servers" class="[^"]*text-nav-text-strong"\s+aria-current="page"`, uitest.Render(t, Page(shell)))
}

// TestPagePhone covers a phone's navigation. A top bar opens the menu as a
// popover. The popover holds the same sidebar. A tab bar marks the page it is
// on. Its Servers tab opens the Servers page.
func TestPagePhone(t *testing.T) {
	t.Parallel()

	shell := shellFor(auth.RoleViewer)
	shell.Active = "account"

	html := uitest.Render(t, Page(shell))
	assert.Contains(t, html, `id="menu" popover`)
	assert.Equal(t, 1, strings.Count(html, `popovertarget="menu"`), "the menu button")
	assert.Regexp(t, `href="/servers" class="[^"]*text-nav-text hover:text-nav-text-strong"`, html)
	assert.Contains(t, html, `aria-label="Main"`)
	assert.Contains(t, html, `aria-label="Menu"`)
	assert.Contains(t, html, `aria-label="Tabs"`)
	assert.Equal(t, 2, strings.Count(html, `data-nav-status="r730xd"`), "live updates reach both sidebars")
	assert.Equal(t, 1, strings.Count(html, `id="nav-Main-r730xd"`), "an ID is on the page once")
	assert.Equal(t, 1, strings.Count(html, `id="nav-Menu-r730xd"`), "an ID is on the page once")
	assert.Regexp(t, `href="/account" class="[^"]*bg-nav-text-strong font-medium text-nav-bg" aria-current="page"`, html)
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

// TestNavStatus covers a server's sidebar entry with its name and status. A
// server that needs attention has a mark. Another has none.
func TestNavStatus(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, NavStatus(NavServer{Name: "r730xd", Status: "iDRAC", Attention: ui.ToneWarn}))
	assert.Contains(t, html, "r730xd")
	assert.Contains(t, html, ">iDRAC<")
	assert.Contains(t, html, dotClass(ui.ToneWarn))

	html = uitest.Render(t, NavStatus(NavServer{Name: "r730xd", Status: "passive", Attention: ui.ToneNormal}))
	assert.Contains(t, html, ">passive<")
	assert.NotContains(t, html, "size-1.5")
}

// TestLiveBar covers the live bar. A live page follows the stream. A paused
// page links to resume. A page without live updates gets no bar.
func TestLiveBar(t *testing.T) {
	t.Parallel()

	live := shellFor(auth.RoleViewer)
	live.Stream, live.Pause, live.AsOf = "/servers/r730xd/live", "/servers/r730xd?paused=1", "12:00:05"

	html := uitest.Render(t, liveBar(live))
	assert.Contains(t, html, `hx-sse:connect="/servers/r730xd/live"`)
	assert.Contains(t, html, `hx-trigger="load, reconnect delay:3s"`, "feed.js starts the stream again")
	assert.Contains(t, html, `hx-config="{&#34;timeout&#34;:45000}"`, "a first connection ends without an answer")
	assert.Contains(t, html, `data-as-of`)
	assert.Contains(t, html, "12:00:05")
	assert.Contains(t, html, `href="/servers/r730xd?paused=1"`)
	assert.NotContains(t, html, "Resume")

	paused := shellFor(auth.RoleViewer)
	paused.Resume, paused.AsOf = "/servers/r730xd", "12:00:05"

	html = uitest.Render(t, liveBar(paused))
	assert.Contains(t, html, "Paused")
	assert.Contains(t, html, `href="/servers/r730xd"`)
	assert.NotContains(t, html, "hx-sse:connect", "a paused page follows no stream")
	assert.NotContains(t, html, "data-as-of", "live updates leave a paused page alone")

	assert.Empty(t, uitest.Render(t, liveBar(shellFor(auth.RoleViewer))))
}

// TestFeedState covers the live bar's Feed value. It starts as connecting. It
// holds the text of every other state for the script, and the longest silence
// the script accepts. Without script it reads as paused.
func TestFeedState(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, feedState())
	assert.Contains(t, html, `data-feed="connecting"`)
	assert.Contains(t, html, `data-feed-timeout="45000"`)
	assert.Contains(t, html, `role="status"`)

	for _, state := range []string{"Connecting", "Live", "Reconnecting", "Paused"} {
		assert.Regexp(t, `>\s*`+state+`\s*</span>`, html)
	}

	shell := shellFor(auth.RoleViewer)
	assert.Contains(t, uitest.Render(t, Page(shell)), `src="`+assets.Path("feed.js")+`" defer`)
}

// TestIsAdmin covers which roles see the admin pages.
func TestIsAdmin(t *testing.T) {
	t.Parallel()

	for role, want := range map[auth.Role]bool{
		auth.RoleAdmin: true, auth.RoleOperator: false, auth.RoleViewer: false, "": false,
	} {
		shell := Shell{Role: role}
		assert.Equal(t, want, shell.IsAdmin(), "%+v", role)
	}
}

// TestDotClass covers each tone's status mark. Only the tones that need
// attention have one.
func TestDotClass(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "bg-critical", dotClass(ui.ToneCritical))
	assert.Equal(t, "bg-warn", dotClass(ui.ToneWarn))
	assert.Empty(t, dotClass(ui.ToneNormal))
	assert.Empty(t, dotClass(ui.ToneInfo))
	assert.Empty(t, dotClass("unknown"))
}

// TestIconOf covers the tab's icon for each need for attention. A warning
// and a critical state get their own marked icons. Anything else gets the
// plain one.
func TestIconOf(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "favicon.svg", iconOf(ui.ToneNormal))
	assert.Equal(t, "favicon.svg", iconOf(ui.ToneInfo))
	assert.Equal(t, "favicon-warn.svg", iconOf(ui.ToneWarn))
	assert.Equal(t, "favicon-critical.svg", iconOf(ui.ToneCritical))
	assert.Equal(t, "favicon.svg", iconOf("unknown"))
}

// TestPageIcon covers the tab's icon on a signed-in page. It shows the
// fleet's need for attention. The live stream finds it by its data
// attribute and replaces the whole link. A signed-out page never shows the
// fleet's state.
func TestPageIcon(t *testing.T) {
	t.Parallel()

	shell := shellFor(auth.RoleViewer)
	shell.Attention = ui.ToneWarn

	html := uitest.Render(t, Page(shell))
	assert.Contains(t, html, `href="`+assets.Path("favicon-warn.svg")+`" data-favicon>`)

	live := uitest.Render(t, LiveIcon(ui.ToneCritical))
	assert.Contains(t, live, `<hx-partial hx-target="[data-favicon]" hx-swap="outerHTML">`)
	assert.Contains(t, live, assets.Path("favicon-critical.svg"))

	page := SignedOutPage()
	signedOut := uitest.Render(t, Notice(&page, "v0.4.0"))
	assert.Contains(t, signedOut, `href="`+assets.Path("favicon.svg")+`" data-favicon>`)
}

// TestLiveBarReadouts covers the label and value pairs a page adds to the
// live bar. They come before the time.
func TestLiveBarReadouts(t *testing.T) {
	t.Parallel()

	live := shellFor(auth.RoleViewer)
	live.Stream, live.AsOf = "/live", "12:00:05"
	live.Readouts = []Readout{{Label: "Dashboard", Value: "Last hour"}}

	html := uitest.Render(t, liveBar(live))
	assert.Contains(t, html, ">Dashboard</span>Last hour</div>")
	assert.Less(t, strings.Index(html, "Dashboard"), strings.Index(html, "As of"))
}
