// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// TestPreferences covers a user's preferences. They are the defaults until
// saved, and then what was saved. A stored field that no longer applies
// falls back to its default.
func TestPreferences(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.signIn(t, "sam", auth.RoleViewer)

	preferences, err := fix.service.Preferences(t.Context(), "sam")
	require.NoError(t, err)
	assert.Equal(t, DefaultPreferences(), preferences)

	saved := Preferences{
		Theme: ThemeDark, Temperature: Fahrenheit, Clock: Clock12, TimeZone: "America/Los_Angeles",
		StartDashboard: "abc", DefaultRange: access.RangeWeek, Live: false,
	}
	require.NoError(t, fix.service.SavePreferences(t.Context(), "sam", saved))

	preferences, err = fix.service.Preferences(t.Context(), "sam")
	require.NoError(t, err)
	assert.Equal(t, saved, preferences)

	require.NoError(t, fix.store.PutPreferences(t.Context(), "sam", `{"theme":"neon"}`, time.Unix(0, 0)))

	preferences, err = fix.service.Preferences(t.Context(), "sam")
	require.NoError(t, err)
	assert.Equal(t, DefaultPreferences(), preferences)

	require.NoError(t, fix.store.PutPreferences(t.Context(), "sam", `{"clock":"12h"}`, time.Unix(0, 0)))

	preferences, err = fix.service.Preferences(t.Context(), "sam")
	require.NoError(t, err)
	assert.Equal(t, Clock12, preferences.Clock)
	assert.True(t, preferences.Live, "a field never saved keeps its default")
}

// TestSavePreferencesRefuses covers preferences gpsu cannot apply. Each is
// refused with [ErrInvalid] naming the preference that is wrong.
func TestSavePreferencesRefuses(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.signIn(t, "sam", auth.RoleViewer)

	for name, change := range map[string]func(*Preferences){
		"theme":       func(p *Preferences) { p.Theme = "neon" },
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
