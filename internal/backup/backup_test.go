// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// discard drops log messages.
type discard struct{}

// cache counts how often it is dropped.
type cache struct {
	// dropped counts the drops.
	dropped int
}

// fixture is a backup service over a real store.
type fixture struct {
	// service is the service.
	service *Service

	// store is the store.
	store *store.Store

	// cache is dropped by restores.
	cache *cache

	// now is the service's clock.
	now time.Time
}

// Debug discards a message.
func (discard) Debug(context.Context, string, ...any) {}

// Info discards a message.
func (discard) Info(context.Context, string, ...any) {}

// Warn discards a message.
func (discard) Warn(context.Context, string, ...any) {}

// Forget counts a drop.
func (c *cache) Forget() {
	c.dropped++
}

// newFixture returns a service over a store with an admin and a viewer. The
// service keeps three backups.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *fixture: the fixture.
func newFixture(t *testing.T) *fixture {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	for _, sighting := range []store.Sighting{
		{Subject: "nick", Name: "Nick", Email: "nick@example.com", GroupRole: "admin"},
		{Subject: "sam", Name: "Sam", Email: "", GroupRole: "viewer"},
	} {
		_, _, err = database.SeeUser(t.Context(), sighting, time.Unix(1000, 0))
		require.NoError(t, err)
	}

	h := &fixture{store: database, cache: &cache{}, now: time.Date(2026, time.October, 21, 3, 0, 0, 0, time.UTC)}
	plans := NewPlanner(PlannerConfig{Store: memorySettings(), Audit: discardAudit{}, Log: discard{}, Now: time.Now})
	require.NoError(t, plans.Save(t.Context(), "nick", Plan{At: util.TimeOfDay{Hour: 3, Minute: 0}, Keep: 3, Daily: true}))

	h.service = New(Config{
		Store: database, Audit: database, Log: discard{}, Now: func() time.Time { return h.now },
		Dir: filepath.Join(t.TempDir(), "backups"), Version: "v0.4.0", Plans: plans, Caches: []Cache{h.cache},
	})

	return h
}

// TestCreate covers a backup made and listed. Its file holds the state and
// only gpsu may read it.
func TestCreate(t *testing.T) {
	t.Parallel()

	h := newFixture(t)

	made, err := h.service.Create(t.Context(), KindManual)
	require.NoError(t, err)
	assert.Equal(t, "20261021T030000Z-manual", made.ID)
	assert.Equal(t, 2, made.Users)
	assert.Equal(t, "v0.4.0", made.Header.Version)
	assert.Equal(t, h.store.Schema(), made.Header.Schema)
	assert.Positive(t, made.Size)

	info, err := os.Stat(h.service.path(made.ID))
	require.NoError(t, err)
	// Windows has no Unix permission bits. Go reports every file there as 0666
	// and every directory as 0777.
	if runtime.GOOS != "windows" {
		assert.Equal(t, os.FileMode(filePerm), info.Mode().Perm())
	}

	listed, err := h.service.List()
	require.NoError(t, err)
	assert.Equal(t, []Backup{made}, listed)
}

// TestListAndPrune covers listing and pruning backups. The newest come first.
// Files that are not backups are left out. The oldest past the number kept are
// deleted.
func TestListAndPrune(t *testing.T) {
	t.Parallel()

	h := newFixture(t)

	empty, err := h.service.List()
	require.NoError(t, err)
	assert.Empty(t, empty, "no directory yet is no backups")

	for range 4 {
		h.now = h.now.Add(time.Hour)
		_, err = h.service.Create(t.Context(), KindScheduled)
		require.NoError(t, err)
	}

	require.NoError(t, os.WriteFile(filepath.Join(h.service.cfg.Dir, "notes.txt"), []byte("x"), 0o600))
	require.NoError(t, os.WriteFile(h.service.path("20261020T010000Z-manual"), []byte("broken"), 0o600))

	listed, err := h.service.List()
	require.NoError(t, err)
	require.Len(t, listed, 3, "the oldest past three is deleted and broken files are left out")
	assert.Equal(t, "20261021T070000Z-scheduled", listed[0].ID)
	assert.Equal(t, "20261021T050000Z-scheduled", listed[2].ID)
}

// TestPruneKeepsWayBack covers manual backups past the number kept. They
// never push out the newest backup from before an upgrade or a restore. An
// older one of those kinds is pruned like any other.
func TestPruneKeepsWayBack(t *testing.T) {
	t.Parallel()

	h := newFixture(t)

	for _, kind := range []Kind{KindBeforeUpgrade, KindBeforeRestore, KindManual, KindManual, KindManual, KindManual} {
		h.now = h.now.Add(time.Hour)
		_, err := h.service.Create(t.Context(), kind)
		require.NoError(t, err)
	}

	ids := func() []string {
		listed, err := h.service.List()
		require.NoError(t, err)

		names := make([]string, 0, len(listed))
		for _, backup := range listed {
			names = append(names, backup.ID)
		}

		return names
	}

	assert.Equal(t, []string{
		"20261021T090000Z-manual", "20261021T080000Z-manual", "20261021T070000Z-manual",
		"20261021T050000Z-before-restore", "20261021T040000Z-before-upgrade",
	}, ids())

	h.now = h.now.Add(time.Hour)
	_, err := h.service.Create(t.Context(), KindBeforeUpgrade)
	require.NoError(t, err)

	assert.Equal(t, []string{
		"20261021T100000Z-before-upgrade", "20261021T090000Z-manual", "20261021T080000Z-manual",
		"20261021T050000Z-before-restore",
	}, ids(), "the older backup from before an upgrade is pruned")
}

// TestLoad covers reading a backup by its ID. An ID that names no backup or
// any other file is not found.
func TestLoad(t *testing.T) {
	t.Parallel()

	h := newFixture(t)

	made, err := h.service.Create(t.Context(), KindManual)
	require.NoError(t, err)

	file, err := h.service.Load(made.ID)
	require.NoError(t, err)
	assert.Equal(t, KindManual, file.Header().Kind)
	assert.Len(t, file.Snapshot().Users, 2)

	for _, id := range []string{"20261021T030000Z-scheduled", "../gpsu", "notes", ""} {
		_, err = h.service.Load(id)
		require.ErrorIs(t, err, ErrNotFound, id)
	}
}

// TestRestore covers a restore. It backs up the state it replaces first. It
// undoes a change and drops the caches. It records itself in the audit log.
func TestRestore(t *testing.T) {
	t.Parallel()

	h := newFixture(t)

	made, err := h.service.Create(t.Context(), KindManual)
	require.NoError(t, err)

	_, err = h.store.ChangeUser(t.Context(), "sam", store.UserChange{RoleOverride: new("operator"), Disabled: nil})
	require.NoError(t, err)

	file, err := h.service.Load(made.ID)
	require.NoError(t, err)

	h.now = h.now.Add(time.Minute)

	before, err := h.service.Restore(t.Context(), "nick", &file, store.Sections{Users: true})
	require.NoError(t, err)
	assert.Equal(t, KindBeforeRestore, before.Header.Kind)

	sam, _, err := h.store.User(t.Context(), "sam")
	require.NoError(t, err)
	assert.Empty(t, sam.RoleOverride)
	assert.Equal(t, 1, h.cache.dropped)

	events, err := h.store.Events(t.Context(), 1)
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, actionRestored, events[0].Action)
	assert.Contains(t, events[0].Detail, "users")

	undo, err := h.service.Load(before.ID)
	require.NoError(t, err)
	assert.Equal(t, "operator", undo.Snapshot().Users[1].RoleOverride, "the replaced state was kept")
}

// TestRestoreRefuses covers a backup from a newer schema and a restore that
// would leave no enabled admin. Neither changes anything.
func TestRestoreRefuses(t *testing.T) {
	t.Parallel()

	h := newFixture(t)

	made, err := h.service.Create(t.Context(), KindManual)
	require.NoError(t, err)

	file, err := h.service.Load(made.ID)
	require.NoError(t, err)

	newer := file
	newer.header.Schema = h.store.Schema() + 1

	_, err = h.service.Restore(t.Context(), "nick", &newer, store.Sections{Users: true})
	require.ErrorIs(t, err, ErrNewerSchema)

	file.snapshot.Users[0].Disabled = true

	_, err = h.service.Restore(t.Context(), "nick", &file, store.Sections{Users: true})
	require.ErrorIs(t, err, store.ErrLastAdmin)
	assert.Zero(t, h.cache.dropped)
}

// TestSectionNames covers naming the sections a restore applies.
func TestSectionNames(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "users, tokens", sectionNames(store.Sections{Users: true, Tokens: true}))
	assert.Empty(t, sectionNames(store.Sections{}))
}

// TestDownload covers taking a copy of a backup. The audit log records it. An
// ID that names no backup is not found.
func TestDownload(t *testing.T) {
	t.Parallel()

	h := newFixture(t)

	made, err := h.service.Create(t.Context(), KindManual)
	require.NoError(t, err)

	data, err := h.service.Download(t.Context(), "nick", made.ID)
	require.NoError(t, err)
	assert.NotEmpty(t, data)

	events, err := h.store.Events(t.Context(), 1)
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, actionDownloaded, events[0].Action)
	assert.Equal(t, made.ID, events[0].Detail)

	_, err = h.service.Download(t.Context(), "nick", "../etc")
	require.ErrorIs(t, err, ErrNotFound)
}

// TestImport covers an uploaded backup. It is kept beside the others and
// marked as uploaded. A file that is not a backup is refused.
func TestImport(t *testing.T) {
	t.Parallel()

	h := newFixture(t)
	file := testFile()

	var upload bytes.Buffer
	require.NoError(t, file.Encode(&upload))

	h.now = h.now.Add(time.Hour)

	kept, err := h.service.Import(t.Context(), &upload)
	require.NoError(t, err)
	assert.Equal(t, "20261021T040000Z-uploaded", kept.ID)
	assert.Equal(t, KindUploaded, kept.Header.Kind)
	assert.Equal(t, file.Header().Created, kept.Header.Created, "it keeps when its state was taken")

	_, err = h.service.Import(t.Context(), strings.NewReader("not a backup"))
	require.ErrorIs(t, err, ErrUnreadable)
}

// TestNotWritten covers a backup directory gpsu can't create. Each way to write a
// backup says why and is logged once. A restore then changes nothing.
func TestNotWritten(t *testing.T) {
	t.Parallel()

	h := newFixture(t)

	made, err := h.service.Create(t.Context(), KindManual)
	require.NoError(t, err)

	file, err := h.service.Load(made.ID)
	require.NoError(t, err)

	_, err = h.store.ChangeUser(t.Context(), "sam", store.UserChange{RoleOverride: new("operator"), Disabled: nil})
	require.NoError(t, err)

	var upload bytes.Buffer
	require.NoError(t, file.Encode(&upload))

	blocker := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(blocker, nil, filePerm))

	log := &counter{}
	h.service.cfg.Dir, h.service.cfg.Log = filepath.Join(blocker, "backups"), log

	_, createErr := h.service.Create(t.Context(), KindManual)
	_, importErr := h.service.Import(t.Context(), &upload)
	_, restoreErr := h.service.Restore(t.Context(), "nick", &file, store.Sections{Users: true})

	for name, failure := range map[string]error{"create": createErr, "import": importErr, "restore": restoreErr} {
		require.ErrorIs(t, failure, ErrNotWritten, name)
		assert.Equal(t, "gpsu's log has the cause.", refusal.Sentence(failure), name)
	}

	assert.Equal(t, int32(3), log.warnings.Load())

	sam, _, err := h.store.User(t.Context(), "sam")
	require.NoError(t, err)
	assert.Equal(t, "operator", sam.RoleOverride)
	assert.Zero(t, h.cache.dropped)
}
