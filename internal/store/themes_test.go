// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTheme returns a theme an admin added at now.
//
// Parameters:
//   - id: its ID.
//   - name: its name.
//   - now: when it was added.
//
// Returns:
//   - *Theme: the theme.
func newTheme(id, name string, now time.Time) *Theme {
	return &Theme{
		Created: now, Updated: now, ID: id, Name: name, Source: "added", Document: `{"name":"` + name + `"}`,
		CreatedBy: "nick", UpdatedBy: "nick",
	}
}

// TestThemes covers adding, reading, renaming, and deleting themes. Themes
// list by name in any case. A name another theme has is refused in any
// case. A theme that does not exist is not found.
func TestThemes(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 1_000_000)

			require.NoError(t, store.CreateTheme(t.Context(), newTheme("t1", "ops Night", now)))
			require.NoError(t, store.CreateTheme(t.Context(), newTheme("t2", "Kanagawa", now)))
			require.ErrorIs(t, store.CreateTheme(t.Context(), newTheme("t3", "OPS NIGHT", now)), ErrNameTaken)
			require.ErrorIs(t, store.CreateTheme(t.Context(), newTheme("t1", "Other", now)), ErrNameTaken)

			themes, err := store.Themes(t.Context())
			require.NoError(t, err)
			require.Len(t, themes, 2)
			assert.Equal(t, "Kanagawa", themes[0].Name)
			assert.Equal(t, *newTheme("t1", "ops Night", now), themes[1])

			later := now.Add(time.Hour)
			renamed := newTheme("t1", "Ops Night", now)
			renamed.Document, renamed.Updated, renamed.UpdatedBy = "{}", later, "sam"
			require.NoError(t, store.UpdateTheme(t.Context(), renamed), "a theme may change its own name's case")

			got, err := store.Theme(t.Context(), "t1")
			require.NoError(t, err)
			assert.Equal(t, "Ops Night", got.Name)
			assert.Equal(t, "{}", got.Document)
			assert.Equal(t, later, got.Updated)
			assert.Equal(t, "sam", got.UpdatedBy)
			assert.Equal(t, now, got.Created)

			clash := newTheme("t2", "OPS NIGHT", later)
			require.ErrorIs(t, store.UpdateTheme(t.Context(), clash), ErrNameTaken)
			require.ErrorIs(t, store.UpdateTheme(t.Context(), newTheme("t9", "New", later)), ErrNotFound)

			require.NoError(t, store.DeleteTheme(t.Context(), "t1"))
			require.ErrorIs(t, store.DeleteTheme(t.Context(), "t1"), ErrNotFound)

			_, err = store.Theme(t.Context(), "t1")
			require.ErrorIs(t, err, ErrNotFound)
		})
	}
}

// TestThemesBackUp covers themes in a backup. A snapshot holds every theme.
// Restoring the settings puts back the themes as they were. A theme added
// since is removed.
func TestThemesBackUp(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 1_000_000)

			require.NoError(t, store.CreateTheme(t.Context(), newTheme("t1", "Ops Night", now)))

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			require.Len(t, snapshot.Themes, 1)

			require.NoError(t, store.DeleteTheme(t.Context(), "t1"))
			require.NoError(t, store.CreateTheme(t.Context(), newTheme("t2", "Since", now)))

			require.NoError(t, store.Restore(t.Context(), "nick", &snapshot, Sections{Settings: true}))

			themes, err := store.Themes(t.Context())
			require.NoError(t, err)
			assert.Equal(t, []Theme{*newTheme("t1", "Ops Night", now)}, themes)
		})
	}
}
