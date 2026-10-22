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
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
)

// TestLiveUpdate covers what a sample changes on a page. Every page gets its
// server's sidebar entry, fan control, badge, and time. Only the server's own
// page gets its tiles.
func TestLiveUpdate(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)
	pages := New(Deps{Overrides: h.overrides, Live: h.hub, Configs: map[string]control.Config{"r730xd": testConfig()}})
	percent := uint8(14)
	sample := live.Sample{
		Time: time.Date(2026, time.October, 21, 14, 30, 5, 0, time.Local), Server: "r730xd", Mode: control.ModeManual,
		CommandPercent: &percent,
	}

	open, err := pages.liveUpdate(t.Context(), &sample, "r730xd", users.DefaultPreferences())
	require.NoError(t, err)

	for _, want := range []string{
		`hx-swap-oob="innerHTML:[data-nav-status=&#39;r730xd&#39;]"`, `[data-control=&#39;r730xd&#39;]`,
		`[data-control-badge=&#39;r730xd&#39;]`, `[data-tiles=&#39;r730xd&#39;]`, "As of 14:30:05",
	} {
		assert.Contains(t, open, want)
	}

	elsewhere, err := pages.liveUpdate(t.Context(), &sample, "", users.DefaultPreferences())
	require.NoError(t, err)
	assert.NotContains(t, elsewhere, "data-tiles")
}

// TestLiveStream covers the live stream: each new sample sent as page
// fragments until the live state closes.
func TestLiveStream(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)

	go func() {
		time.Sleep(100 * time.Millisecond)
		h.hub.Record("r730xd", &control.Sample{Time: time.Now(), Mode: control.ModeAuto})
		time.Sleep(100 * time.Millisecond)
		h.hub.Close()
	}()

	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/live?server=r730xd", http.NoBody)

	response, err := h.app.Test(request, fiber.TestConfig{Timeout: 5 * time.Second})
	require.NoError(t, err)

	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	assert.Equal(t, "text/event-stream", response.Header.Get("Content-Type"))
	assert.Contains(t, string(body), "data: ")
	assert.Contains(t, string(body), "iDRAC")
	assert.Contains(t, string(body), "data-tiles")
}

// TestLiveBar covers the live bar. A page follows the stream, and a server's
// page asks for its tiles. A paused page offers to resume.
func TestLiveBar(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)
	quiet(h)

	_, body := h.get(t, "/servers/r730xd")
	assert.Contains(t, body, `hx-sse:connect="/live?server=r730xd"`)
	assert.Contains(t, body, `href="/servers/r730xd?live=off"`)

	_, body = h.get(t, "/servers/r730xd?live=off")
	assert.NotContains(t, body, "hx-sse:connect")
	assert.Contains(t, body, "Paused")
	assert.Contains(t, body, `href="/servers/r730xd" class="hover:text-text">Resume`)
}
