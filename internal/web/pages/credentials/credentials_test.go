// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package credentials

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
)

// now is the fixed current time of these tests.
var now = time.Date(2026, time.October, 21, 14, 30, 0, 0, time.UTC)

// viewer returns preferences in UTC on a 12-hour clock.
//
// Returns:
//   - *users.Preferences: the preferences.
func viewer() *users.Preferences {
	preferences := users.DefaultPreferences()
	preferences.TimeZone, preferences.Clock = "UTC", users.Clock12

	return &preferences
}

// TestLogins covers the rows of a user's logins. A login used within a
// minute or two shows as active now. The viewer's own login is marked.
// Times follow the viewer's zone and clock.
func TestLogins(t *testing.T) {
	t.Parallel()

	rows := Logins([]store.Login{
		{ID: "mine", Kind: store.LoginBrowser, Created: now.Add(-time.Hour), LastSeen: now.Add(-time.Minute)},
		{ID: "other", Kind: store.LoginCLI, Created: now.Add(-48 * time.Hour), LastSeen: now.Add(-24 * time.Hour)},
	}, "mine", viewer(), now)

	require.Len(t, rows, 2)
	assert.True(t, rows[0].Current)
	assert.Equal(t, "now", rows[0].LastActive)
	assert.Equal(t, "10-21 1:30 PM", rows[0].Started)
	assert.False(t, rows[1].Current)
	assert.Equal(t, "10-20 2:30 PM", rows[1].LastActive)
	assert.Equal(t, "CLI", rows[1].Kind)
	assert.Empty(t, Logins(nil, "", viewer(), now))
}

// TestTokens covers the rows of a user's tokens. A token never used says so.
// A token that ends within the warning is marked.
func TestTokens(t *testing.T) {
	t.Parallel()

	used := now.Add(-time.Hour)
	rows := Tokens([]users.Token{
		{ID: "A", Name: "cron", Expires: now.Add(72 * time.Hour), LastUsed: &used},
		{ID: "B", Name: "ha", Expires: now.Add(60 * 24 * time.Hour)},
	}, viewer(), now, 7*24*time.Hour)

	require.Len(t, rows, 2)
	assert.Equal(t, "10-21 1:30 PM", rows[0].LastUsed)
	assert.True(t, rows[0].Soon)
	assert.Equal(t, "never", rows[1].LastUsed)
	assert.False(t, rows[1].Soon)
	assert.Equal(t, "2026-12-20", rows[1].Expires)
}

// TestClientOf covers naming what signed in from its User-Agent.
func TestClientOf(t *testing.T) {
	t.Parallel()

	for agent, want := range map[string]string{
		"Mozilla/5.0 (Windows NT 10.0) AppleWebKit/537.36 Chrome/130.0 Safari/537.36 Edg/130.0":          "Edge on Windows",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) AppleWebKit/605.1.15 Version/18.0 Safari/605.1.15": "Safari on macOS",
		"Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 Chrome/130.0 Mobile Safari/537.36":           "Chrome on Android",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Version/18.0 Mobile Safari/604.1":        "Safari on iOS",
		"Mozilla/5.0 (X11; Linux x86_64) Firefox/141.0":                                                  "Firefox on Linux",
		"curl/8.10": "Browser",
	} {
		assert.Equal(t, want, clientOf(&store.Login{Kind: store.LoginBrowser, UserAgent: agent}), agent)
	}

	assert.Equal(t, "Command line", clientOf(&store.Login{Kind: store.LoginCLI, UserAgent: "gpsu/0.4.0"}))
	assert.Equal(t, "CLI", kindOf(store.LoginCLI))
	assert.Equal(t, "Browser", kindOf(store.LoginBrowser))
}
