// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
)

// TestRevokeLogin covers ending one login. The page confirms it. A login
// that is not the user's is not found. Any other failure is an error.
func TestRevokeLogin(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleViewer)
	h.users.EXPECT().RevokeLogin(mock.Anything, "viewer", "viewer", "l2").Return(nil).Once()
	h.users.EXPECT().RevokeLogin(mock.Anything, "viewer", "viewer", "l2").Return(users.ErrNotFound).Once()
	h.users.EXPECT().RevokeLogin(mock.Anything, "viewer", "viewer", "l2").Return(errors.New("gone")).Once()

	reply := h.page.Post(t, "/account/logins/l2/revoke", url.Values{})
	require.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/account?done=login", reply.Header.Get("Location"))

	assert.Equal(t, http.StatusNotFound, h.page.Post(t, "/account/logins/l2/revoke", url.Values{}).Status)
	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/account/logins/l2/revoke", url.Values{}).Status)
}

// TestSignOutEverywhere covers ending every login and token. The browser
// lands on the signed-out page. A failure is an error.
func TestSignOutEverywhere(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleViewer)
	h.users.EXPECT().SignOutEverywhere(mock.Anything, "viewer", "viewer").Return(nil).Once()
	h.users.EXPECT().SignOutEverywhere(mock.Anything, "viewer", "viewer").Return(errors.New("gone")).Once()

	reply := h.page.Post(t, "/account/sign-out", url.Values{})
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, "Signed out")

	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/account/sign-out", url.Values{}).Status)
}

// TestClientOf covers naming what signed in from its User-Agent.
func TestClientOf(t *testing.T) {
	t.Parallel()

	for agent, want := range map[string]string{
		"Mozilla/5.0 (Windows NT 10.0) AppleWebKit/537.36 Chrome/130.0 Safari/537.36 Edg/130.0":          "Edge on Windows",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) AppleWebKit/605.1.15 Version/18.0 Safari/605.1.15": "Safari on macOS",
		"Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 Chrome/130.0 Mobile Safari/537.36":           "Chrome on Android",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Version/18.0 Mobile Safari/604.1":        "Safari on iOS",
		"curl/8.10": "Browser",
	} {
		assert.Equal(t, want, clientOf(&store.Login{Kind: store.LoginBrowser, UserAgent: agent}), agent)
	}

	assert.Equal(t, "Command line", clientOf(&store.Login{Kind: store.LoginCLI, UserAgent: "gpsu/0.4.0"}))
	assert.Equal(t, "CLI", kindOf(store.LoginCLI))
	assert.Equal(t, "Browser", kindOf(store.LoginBrowser))
}

// TestLoginsOf covers the logins listed on the page. A login used within a
// minute or two shows as active now. This browser's login is marked. Times
// follow the user's zone and clock.
func TestLoginsOf(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.October, 21, 14, 30, 0, 0, time.UTC)
	preferences := users.DefaultPreferences()
	preferences.TimeZone, preferences.Clock = "UTC", users.Clock12
	view := frame.Page{Preferences: preferences, Caller: users.Caller{LoginID: "mine"}}

	listed := loginsOf([]store.Login{
		{ID: "mine", Kind: store.LoginBrowser, Created: now.Add(-time.Hour), LastSeen: now.Add(-time.Minute)},
		{ID: "other", Kind: store.LoginCLI, Created: now.Add(-48 * time.Hour), LastSeen: now.Add(-24 * time.Hour)},
	}, &view, now)

	require.Len(t, listed, 2)
	assert.True(t, listed[0].Current)
	assert.Equal(t, "now", listed[0].LastActive)
	assert.Equal(t, "10-21 1:30 PM", listed[0].Started)
	assert.False(t, listed[1].Current)
	assert.Equal(t, "10-20 2:30 PM", listed[1].LastActive)
	assert.Equal(t, "CLI", listed[1].Kind)
}
