// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/store"
)

// quietLog drops what a service logs.
type quietLog struct{}

// Warn drops the message.
func (quietLog) Warn(context.Context, string, ...any) {}

// newService returns a service over a fresh store.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *Service: the service.
//   - *store.Store: its store.
func newService(t *testing.T) (*Service, *store.Store) {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	return New(Config{Store: database, Log: quietLog{}, Now: time.Now}), database
}

// TestServiceThemes covers adding, changing, and removing themes. A new
// theme gets an ID and joins the catalog after gpsu's own. A name gpsu
// ships or another theme has is refused in any case. Each change is
// audited. gpsu's own themes cannot change.
func TestServiceThemes(t *testing.T) {
	t.Parallel()

	service, database := newService(t)

	night := validTheme()
	night.Credit = nil

	id, err := service.Add(t.Context(), "nick", night)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(id, idPrefix))

	imported := validTheme()
	imported.Name, imported.Source = "Kanagawa Copy", Imported

	importedID, err := service.Add(t.Context(), "nick", imported)
	require.NoError(t, err)

	for _, name := range []string{"night", "DRACULA"} {
		clash := validTheme()
		clash.Name = name
		_, err = service.Add(t.Context(), "nick", clash)
		require.ErrorIs(t, err, ErrNameTaken, name)
	}

	bad := validTheme()
	bad.Kind = "dim"
	_, err = service.Add(t.Context(), "nick", bad)
	require.ErrorIs(t, err, ErrInvalid)

	entries, err := service.Catalog(t.Context())
	require.NoError(t, err)
	require.Len(t, entries, len(Builtins())+2)
	assert.Equal(t, LightID, entries[0].Theme.ID)
	assert.Equal(t, importedID, entries[len(entries)-2].Theme.ID)
	assert.Equal(t, Imported, entries[len(entries)-2].Theme.Source)

	entry, err := service.Entry(t.Context(), id)
	require.NoError(t, err)
	assert.Equal(t, Added, entry.Theme.Source)
	assert.Len(t, entry.Hash, hashLength)
	assert.Equal(t, SheetPath(id)+"?v="+entry.Hash, entry.Href())

	changed := entry.Theme.Clone()
	changed.Name, changed.Source = "Ops Night", Imported
	changed.Palette[RoleAccent] = white
	require.NoError(t, service.Change(t.Context(), "sam", changed))

	after, err := service.Entry(t.Context(), id)
	require.NoError(t, err)
	assert.Equal(t, "Ops Night", after.Theme.Name)
	assert.Equal(t, Added, after.Theme.Source, "the source stays")
	assert.NotEqual(t, entry.Hash, after.Hash, "new colors get a new version")

	changed.Name = "kanagawa copy"
	require.ErrorIs(t, service.Change(t.Context(), "sam", changed), ErrNameTaken)

	builtin, _ := BuiltinTheme("dracula")
	require.ErrorIs(t, service.Change(t.Context(), "sam", builtin), ErrBuiltin)
	require.ErrorIs(t, service.Remove(t.Context(), "sam", "dracula"), ErrBuiltin)

	missing := validTheme()
	missing.ID = "custom-gone"
	require.ErrorIs(t, service.Change(t.Context(), "sam", missing), ErrNotFound)
	require.ErrorIs(t, service.Remove(t.Context(), "sam", "custom-gone"), ErrNotFound)

	require.NoError(t, service.Remove(t.Context(), "sam", id))
	_, err = service.Entry(t.Context(), id)
	require.ErrorIs(t, err, ErrNotFound)

	events, err := database.Events(t.Context(), 10)
	require.NoError(t, err)

	actions := make([]string, 0, len(events))
	for _, event := range events {
		actions = append(actions, event.Action+" "+event.Detail)
	}

	assert.Equal(t, []string{
		"delete theme Ops Night", "change theme Ops Night", "import theme Kanagawa Copy", "add theme Night",
	}, actions)
}

// TestServiceDefaults covers the site's defaults and picking themes. gpsu's
// own apply until an admin changes them. A choice's empty fields take the
// defaults. A theme that is gone or of the wrong kind falls back. Removing
// a default theme puts gpsu's own back.
func TestServiceDefaults(t *testing.T) {
	t.Parallel()

	service, _ := newService(t)

	defaults, err := service.Defaults(t.Context())
	require.NoError(t, err)
	assert.Equal(t, DefaultChoice(), defaults)

	night := validTheme()
	id, err := service.Add(t.Context(), "nick", night)
	require.NoError(t, err)

	require.NoError(t, service.SaveDefaults(t.Context(), "nick", Choice{Mode: ModeDark, Light: "github-light", Dark: id}))

	for _, invalid := range []Choice{
		{Mode: "", Light: "github-light", Dark: id},
		{Mode: ModeDark, Light: id, Dark: id},
		{Mode: ModeDark, Light: "github-light", Dark: "gone"},
		{Mode: "dim", Light: "github-light", Dark: id},
	} {
		require.ErrorIs(t, service.SaveDefaults(t.Context(), "nick", invalid), ErrInvalid)
	}

	picked, err := service.Pick(t.Context(), Choice{})
	require.NoError(t, err)
	assert.Equal(t, ModeDark, picked.Mode)
	assert.Equal(t, "github-light", picked.Light.Theme.ID)
	assert.Equal(t, id, picked.Dark.Theme.ID)

	picked, err = service.Pick(t.Context(), Choice{Mode: ModeLight, Light: "dracula", Dark: "nord"})
	require.NoError(t, err)
	assert.Equal(t, ModeLight, picked.Mode)
	assert.Equal(t, "github-light", picked.Light.Theme.ID, "a dark theme cannot be the light one")
	assert.Equal(t, "nord", picked.Dark.Theme.ID)

	require.NoError(t, service.Remove(t.Context(), "nick", id))

	defaults, err = service.Defaults(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Choice{Mode: ModeDark, Light: "github-light", Dark: DarkID}, defaults)
}

// TestServiceStoredJunk covers stored data gpsu cannot read. A broken theme
// is left out. Broken defaults give gpsu's own.
func TestServiceStoredJunk(t *testing.T) {
	t.Parallel()

	service, database := newService(t)
	now := time.Now()

	require.NoError(t, database.CreateTheme(t.Context(), &store.Theme{
		Created: now, Updated: now, ID: "custom-broken", Name: "Broken", Source: "added", Document: "{",
		CreatedBy: "nick", UpdatedBy: "nick",
	}))
	require.NoError(t, database.PutSetting(t.Context(), settingName, `{"mode":"dim"}`, now, "nick"))

	_, err := service.Entry(t.Context(), "custom-broken")
	require.ErrorIs(t, err, ErrNotFound)

	defaults, err := service.Defaults(t.Context())
	require.NoError(t, err)
	assert.Equal(t, DefaultChoice(), defaults)

	require.NoError(t, database.PutSetting(t.Context(), settingName, `{"mode":"light","light":"","dark":"nord"}`, now,
		"nick"))
	service.Forget()

	defaults, err = service.Defaults(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Choice{Mode: ModeLight, Light: LightID, Dark: "nord"}, defaults)
}

// TestSheetNames covers stylesheet paths. A path names its theme. Anything
// else names none.
func TestSheetNames(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "/themes/dracula.css", SheetPath("dracula"))

	id, found := SheetID("dracula.css")
	assert.True(t, found)
	assert.Equal(t, "dracula", id)

	for _, name := range []string{"dracula", ".css", "dracula.js"} {
		_, found = SheetID(name)
		assert.False(t, found, name)
	}
}

// TestServiceDuplicate covers copying a theme. A copy of a bundled theme
// looks the same without overrides. Its palette holds every role and its
// credit stays. A second copy gets a number. A copy of an added theme keeps
// its overrides. A theme that does not exist cannot be copied.
func TestServiceDuplicate(t *testing.T) {
	t.Parallel()

	service, _ := newService(t)

	id, err := service.Duplicate(t.Context(), "nick", "dracula")
	require.NoError(t, err)

	original, err := service.Entry(t.Context(), "dracula")
	require.NoError(t, err)

	copied, err := service.Entry(t.Context(), id)
	require.NoError(t, err)
	assert.Equal(t, "Dracula copy", copied.Theme.Name)
	assert.Equal(t, Added, copied.Theme.Source)
	assert.Empty(t, copied.Theme.Overrides)
	assert.Equal(t, original.Theme.Credit, copied.Theme.Credit)
	assert.Equal(t, original.Resolved.Colors, copied.Resolved.Colors, "the copy looks the same")

	for _, group := range Groups() {
		for _, role := range group.Roles {
			assert.Contains(t, copied.Theme.Palette, role)
		}
	}

	again, err := service.Duplicate(t.Context(), "nick", "dracula")
	require.NoError(t, err)

	second, err := service.Entry(t.Context(), again)
	require.NoError(t, err)
	assert.Equal(t, "Dracula copy 2", second.Theme.Name)

	gpsu, err := service.Duplicate(t.Context(), "nick", DarkID)
	require.NoError(t, err)

	plain, err := service.Entry(t.Context(), gpsu)
	require.NoError(t, err)
	assert.Empty(t, plain.Theme.Overrides, "gpsu's own drop their overrides")

	custom := validTheme()
	custom.Overrides = Colors{AccentHover: white}
	customID, err := service.Add(t.Context(), "nick", custom)
	require.NoError(t, err)

	copyID, err := service.Duplicate(t.Context(), "nick", customID)
	require.NoError(t, err)

	kept, err := service.Entry(t.Context(), copyID)
	require.NoError(t, err)
	assert.Equal(t, Colors{AccentHover: white}, kept.Theme.Overrides)

	_, err = service.Duplicate(t.Context(), "nick", "gone")
	require.ErrorIs(t, err, ErrNotFound)
}

// TestFreeName covers naming a copy. A long name is cut to make room for the
// suffix.
func TestFreeName(t *testing.T) {
	t.Parallel()

	empty := &catalog{byID: map[string]int{}, entries: nil, defaults: DefaultChoice()}
	long := strings.Repeat("n", MaxName)

	name := empty.freeName(long)
	assert.Len(t, []rune(name), MaxName)
	assert.True(t, strings.HasSuffix(name, " copy"))
}
