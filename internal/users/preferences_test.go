// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/theme"
)

// TestPreferences covers a user's preferences. They are the defaults until
// saved. Then they are what was saved. A stored field that no longer applies
// falls back to its default.
func TestPreferences(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.signIn(t, "sam", auth.RoleViewer)

	preferences, err := fix.service.Preferences(t.Context(), "sam")
	require.NoError(t, err)
	assert.Equal(t, DefaultPreferences(), preferences)

	saved := Preferences{
		Mode: theme.ModeDark, LightTheme: "github-light", DarkTheme: "dracula", Temperature: Fahrenheit, Clock: Clock12,
		TimeZone:       "America/Los_Angeles",
		StartDashboard: "abc", DefaultRange: access.RangeWeek, Live: false,
	}
	require.NoError(t, fix.service.SavePreferences(t.Context(), "sam", saved))

	preferences, err = fix.service.Preferences(t.Context(), "sam")
	require.NoError(t, err)
	assert.Equal(t, saved, preferences)

	require.NoError(t, fix.store.PutPreferences(t.Context(), "sam", `{"mode":"neon"}`, time.Unix(0, 0)))

	preferences, err = fix.service.Preferences(t.Context(), "sam")
	require.NoError(t, err)
	assert.Equal(t, DefaultPreferences(), preferences)

	require.NoError(t, fix.store.PutPreferences(t.Context(), "sam", `{"clock":"12h"}`, time.Unix(0, 0)))

	preferences, err = fix.service.Preferences(t.Context(), "sam")
	require.NoError(t, err)
	assert.Equal(t, Clock12, preferences.Clock)
	assert.True(t, preferences.Live, "a field never saved keeps its default")
	assert.Equal(t, theme.Choice{Mode: "", Light: "", Dark: ""}, preferences.Themes(), "the site's themes apply")
}

// TestSavePreferencesRefuses covers preferences gpsu cannot apply. Each is
// refused with [ErrInvalid] naming the preference that is wrong.
func TestSavePreferencesRefuses(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.signIn(t, "sam", auth.RoleViewer)

	for name, change := range map[string]func(*Preferences){
		"mode":        func(p *Preferences) { p.Mode = "neon" },
		"theme":       func(p *Preferences) { p.DarkTheme = strings.Repeat("x", 65) },
		"temperature": func(p *Preferences) { p.Temperature = "kelvin" },
		"clock":       func(p *Preferences) { p.Clock = "36h" },
		"range":       func(p *Preferences) { p.DefaultRange = "2w" },
		"time zone":   func(p *Preferences) { p.TimeZone = "Mars/Olympus" },
		"dashboard":   func(p *Preferences) { p.StartDashboard = string(make([]byte, 65)) },
	} {
		preferences := DefaultPreferences()
		change(&preferences)
		err := fix.service.SavePreferences(t.Context(), "sam", preferences)
		require.ErrorIs(t, err, ErrInvalid, name)
		require.ErrorContains(t, err, name, "the error names what is wrong")
	}

	_, err := fix.store.Preferences(t.Context(), "sam")
	require.ErrorIs(t, err, store.ErrNotFound)
}

// TestClockTime covers a time of day on each clock.
func TestClockTime(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, time.October, 21, 14, 30, 0, 0, time.UTC)
	preferences := DefaultPreferences()
	assert.Equal(t, "14:30", preferences.ClockTime(at))

	preferences.Clock = Clock12
	assert.Equal(t, "2:30 PM", preferences.ClockTime(at))
}

// TestDegrees covers each temperature unit and its conversion from and back
// to Celsius.
func TestDegrees(t *testing.T) {
	t.Parallel()

	preferences := DefaultPreferences()
	unit, convert := preferences.Degrees()
	assert.Equal(t, "°C", unit)
	assert.InDelta(t, 75.0, convert(75), 0)
	assert.InDelta(t, 75.0, preferences.Celsius(75), 0)

	preferences.Temperature = Fahrenheit
	unit, convert = preferences.Degrees()
	assert.Equal(t, "°F", unit)
	assert.InDelta(t, 212.0, convert(100), 1e-9)
	assert.InDelta(t, 100.0, preferences.Celsius(212), 1e-9)
}

// TestLocation covers the time zone a user sees. A user's own zone wins. The
// server's zone stands in when they follow the browser or name a zone that
// does not load.
func TestLocation(t *testing.T) {
	t.Parallel()

	preferences := DefaultPreferences()
	assert.Equal(t, time.Local, preferences.Location())

	preferences.TimeZone = "Europe/Berlin"
	assert.Equal(t, "Europe/Berlin", preferences.Location().String())

	preferences.TimeZone = "Mars/Olympus"
	assert.Equal(t, time.Local, preferences.Location())
}
