// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// memoryStore keeps targets and audit entries in memory.
type memoryStore struct {
	// rows are the targets.
	rows []store.NotificationTarget

	// audits are the audit entries' actions.
	audits []string

	// history holds the notifications from oldest to newest.
	history []store.NotificationRecord

	// mu guards the fields above.
	mu sync.Mutex
}

// NotificationTargets returns the targets.
//
// Parameters:
//   - ctx: unused.
//
// Returns:
//   - []store.NotificationTarget: the targets.
//   - error: always nil.
func (m *memoryStore) NotificationTargets(context.Context) ([]store.NotificationTarget, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	return slices.Clone(m.rows), nil
}

// SaveNotificationTarget adds or replaces a target.
//
// Parameters:
//   - ctx: unused.
//   - target: the target.
//
// Returns:
//   - error: always nil.
func (m *memoryStore) SaveNotificationTarget(_ context.Context, target *store.NotificationTarget) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	index := slices.IndexFunc(m.rows, func(row store.NotificationTarget) bool { return row.ID == target.ID })
	if index < 0 {
		m.rows = append(m.rows, *target)
	} else {
		m.rows[index] = *target
	}

	return nil
}

// DeleteNotificationTarget removes a target.
//
// Parameters:
//   - ctx: unused.
//   - id: the target.
//
// Returns:
//   - error: [store.ErrNotFound] for a target that does not exist.
func (m *memoryStore) DeleteNotificationTarget(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	index := slices.IndexFunc(m.rows, func(row store.NotificationTarget) bool { return row.ID == id })
	if index < 0 {
		return store.ErrNotFound
	}

	m.rows = slices.Delete(m.rows, index, index+1)

	return nil
}

// SaveNotification keeps a notification. It replaces the one with its ID.
//
// Parameters:
//   - ctx: unused.
//   - record: the notification.
//
// Returns:
//   - error: always nil.
func (m *memoryStore) SaveNotification(_ context.Context, record *store.NotificationRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	index := slices.IndexFunc(m.history, func(kept store.NotificationRecord) bool { return kept.ID == record.ID })
	if index < 0 {
		m.history = append(m.history, *record)
	} else {
		m.history[index] = *record
	}

	return nil
}

// NotificationHistory returns the notifications before a time. The newest
// come first.
//
// Parameters:
//   - ctx: unused.
//   - before: the time to page back from, or the zero time for now.
//   - limit: the most to return.
//
// Returns:
//   - []store.NotificationRecord: the notifications.
//   - error: always nil.
func (m *memoryStore) NotificationHistory(
	_ context.Context, before time.Time, limit int,
) ([]store.NotificationRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var records []store.NotificationRecord

	for i := len(m.history) - 1; i >= 0 && len(records) < limit; i-- {
		if before.IsZero() || m.history[i].Time.Before(before) {
			records = append(records, m.history[i])
		}
	}

	return records, nil
}

// Audit keeps an entry's action.
//
// Parameters:
//   - ctx: unused.
//   - event: the entry.
//
// Returns:
//   - error: always nil.
func (m *memoryStore) Audit(_ context.Context, event store.Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.audits = append(m.audits, event.Action+": "+event.Detail)

	return nil
}

// testKeys returns a keyring from a key of one repeated character.
//
// Parameters:
//   - t: the test.
//   - seed: the character.
//
// Returns:
//   - *seal.Key: the key.
func testKey(t *testing.T, seed string) *seal.Key {
	t.Helper()

	key, err := seal.NewKey(secret.Secret(strings.Repeat(seed, seal.MinMaterial)))
	require.NoError(t, err)

	return key
}

// managed is a manager with what it works with.
type managed struct {
	// manager is the manager.
	manager *Manager

	// store keeps its targets and audit entries.
	store *memoryStore

	// gotify is a target to add.
	gotify *fakeGotify

	// url is gotify's URL.
	url secret.Secret

	// now is the manager's clock.
	now time.Time
}

// newManaged returns a loaded manager with one target from the
// configuration file. It holds the given keys when there are any.
//
// Parameters:
//   - t: the test.
//   - keys: the keys, or nil for a manager without them.
//
// Returns:
//   - *managed: the manager.
func newManaged(t *testing.T, keys *seal.Keyring) *managed {
	t.Helper()

	notifier, _, log := newNotifier(t, SeverityInfo)
	fake, target := startGotify(t)
	static := notifier.workers["phone"].sender.target
	memory := &memoryStore{rows: nil, audits: nil, history: nil, mu: sync.Mutex{}}
	fix := &managed{manager: nil, store: memory, gotify: fake, url: target.URL, now: time.Unix(1000, 0)}

	fix.manager = NewManager(ManagerConfig{
		Store: memory, Audit: memory, Notifier: notifier, Keys: keys, Log: log,
		Now: func() time.Time { return fix.now }, Static: []Target{static},
	})
	require.NoError(t, fix.manager.Load(t.Context()))

	return fix
}

// TestManagerReadOnly covers a manager without keys. It lists the targets
// from the configuration file and changes nothing.
func TestManagerReadOnly(t *testing.T) {
	t.Parallel()

	fix := newManaged(t, nil)

	assert.False(t, fix.manager.Editable())

	views := fix.manager.List()
	require.Len(t, views, 1)
	assert.Equal(t, "config-phone", views[0].ID)
	assert.True(t, views[0].FromConfig)
	assert.Equal(t, "gotify://127.0.0.1", views[0].Display)

	_, err := fix.manager.Create(t.Context(), "sam", &Draft{URL: fix.url, Name: "team", MinSeverity: SeverityInfo})
	require.ErrorIs(t, err, ErrReadOnly)
	require.ErrorIs(t, fix.manager.Delete(t.Context(), "sam", "x"), ErrReadOnly)
}

// TestManagerCreate covers adding a target. Its URL is sealed in the store
// and never shown again. The notifier sends to it at once. The change is
// audited without the URL.
func TestManagerCreate(t *testing.T) {
	t.Parallel()

	fix := newManaged(t, seal.NewKeyring(testKey(t, "k")))

	view, err := fix.manager.Create(t.Context(), "sam",
		&Draft{URL: fix.url, Name: " team ", MinSeverity: SeverityWarning, Enabled: true})
	require.NoError(t, err)

	assert.Equal(t, "team", view.Name)
	assert.Equal(t, "gotify://127.0.0.1", view.Display)
	assert.Equal(t, SeverityWarning, view.MinSeverity)
	assert.Equal(t, "sam", view.UpdatedBy)
	assert.False(t, view.NeedsURL)

	require.Len(t, fix.store.rows, 1)
	assert.False(t, bytes.Contains(fix.store.rows[0].SealedURL, []byte(gotifyToken)), "the URL is sealed")
	assert.Equal(t, []string{"notify-target-created: team (gotify://127.0.0.1)"}, fix.store.audits)
	assert.Contains(t, fix.manager.cfg.Notifier.workers, "team")
	assert.Len(t, fix.manager.List(), 2)
}

// TestManagerRejects covers drafts that cannot be saved. A draft may lack a
// URL or a name. Its name may be taken already. Shoutrrr may refuse its URL.
// Its severity may be unknown.
func TestManagerRejects(t *testing.T) {
	t.Parallel()

	fix := newManaged(t, seal.NewKeyring(testKey(t, "k")))

	_, err := fix.manager.Create(t.Context(), "sam", &Draft{URL: fix.url, Name: "team", MinSeverity: SeverityInfo})
	require.NoError(t, err)

	for name, draft := range map[string]Draft{
		"no URL":           {URL: "", Name: "other", MinSeverity: SeverityInfo},
		"no name":          {URL: fix.url, Name: " ", MinSeverity: SeverityInfo},
		"config name":      {URL: fix.url, Name: "phone", MinSeverity: SeverityInfo},
		"taken name":       {URL: fix.url, Name: "team", MinSeverity: SeverityInfo},
		"refused URL":      {URL: "nosuch://x", Name: "other", MinSeverity: SeverityInfo},
		"unknown severity": {URL: fix.url, Name: "other", MinSeverity: 9},
	} {
		_, err = fix.manager.Create(t.Context(), "sam", &draft)
		require.ErrorIs(t, err, ErrInvalid, name)
	}
}

// TestManagerUpdateDelete covers changing and removing a target. An empty URL
// keeps the URL it has. A disabled target receives nothing. A target from
// the configuration file changes only there.
func TestManagerUpdateDelete(t *testing.T) {
	t.Parallel()

	fix := newManaged(t, seal.NewKeyring(testKey(t, "k")))

	view, err := fix.manager.Create(t.Context(), "sam",
		&Draft{URL: fix.url, Name: "team", MinSeverity: SeverityInfo, Enabled: true})
	require.NoError(t, err)

	view, err = fix.manager.Update(t.Context(), "alex", view.ID,
		&Draft{URL: "", Name: "pager", MinSeverity: SeverityCritical, Enabled: false})
	require.NoError(t, err)
	assert.Equal(t, "pager", view.Name)
	assert.False(t, view.NeedsURL, "the URL is kept")
	assert.NotContains(t, fix.manager.cfg.Notifier.workers, "pager", "a disabled target receives nothing")

	_, err = fix.manager.Update(t.Context(), "alex", "config-phone", &Draft{Name: "x", MinSeverity: SeverityInfo})
	require.ErrorIs(t, err, ErrInvalid)

	_, err = fix.manager.Update(t.Context(), "alex", "missing", &Draft{Name: "x", MinSeverity: SeverityInfo})
	require.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, fix.manager.Delete(t.Context(), "alex", view.ID))
	require.ErrorIs(t, fix.manager.Delete(t.Context(), "alex", view.ID), ErrNotFound)
	assert.Empty(t, fix.store.rows)
	assert.Equal(t, "notify-target-deleted: pager (gotify://127.0.0.1)", fix.store.audits[2])
}

// TestManagerLoad covers loading stored targets after the key changes. A URL
// sealed under a previous key opens and is sealed again under the current
// one. A URL sealed under a key that is gone must be entered again. It
// receives nothing until it is.
func TestManagerLoad(t *testing.T) {
	t.Parallel()

	old, current := testKey(t, "o"), testKey(t, "c")
	first := newManaged(t, seal.NewKeyring(old))

	for _, name := range []string{"kept", "lost"} {
		_, err := first.manager.Create(t.Context(), "sam",
			&Draft{URL: first.url, Name: name, MinSeverity: SeverityInfo, Enabled: true})
		require.NoError(t, err)
	}

	rows := first.store.rows
	lost := seal.NewKeyring(testKey(t, "x"))
	rows[1].SealedURL, rows[1].KeyID = lost.Seal(first.url, sealLabel+rows[1].ID)

	second := newManaged(t, seal.NewKeyring(current, old))
	second.store.rows = slices.Clone(rows)
	require.NoError(t, second.manager.Load(t.Context()))

	assert.Equal(t, current.ID(), second.store.rows[0].KeyID, "sealed again under the current key")

	views := second.manager.List()
	require.Len(t, views, 3)
	assert.False(t, views[1].NeedsURL)
	assert.True(t, views[2].NeedsURL)
	assert.Contains(t, second.manager.cfg.Notifier.workers, "kept")
	assert.NotContains(t, second.manager.cfg.Notifier.workers, "lost")

	_, err := second.manager.Update(t.Context(), "sam", views[2].ID,
		&Draft{URL: "", Name: "lost", MinSeverity: SeverityInfo, Enabled: true})
	require.ErrorIs(t, err, ErrInvalid, "an enabled target needs its URL")

	view, err := second.manager.Update(t.Context(), "sam", views[2].ID,
		&Draft{URL: second.url, Name: "lost", MinSeverity: SeverityInfo, Enabled: true})
	require.NoError(t, err)
	assert.False(t, view.NeedsURL)
}

// TestManagerTest covers a test from the web UI. It reaches the target at
// once. That holds for a target from the configuration file too. A second
// test within ten seconds is refused. Each test is audited.
func TestManagerTest(t *testing.T) {
	t.Parallel()

	fix := newManaged(t, seal.NewKeyring(testKey(t, "k")))

	view, err := fix.manager.Create(t.Context(), "sam",
		&Draft{URL: fix.url, Name: "team", MinSeverity: SeverityCritical, Enabled: true})
	require.NoError(t, err)

	require.NoError(t, fix.manager.Test(t.Context(), "sam", view.ID))
	require.Len(t, fix.gotify.received(), 1)
	assert.Equal(t, "gpsu test notification", fix.gotify.received()[0].Title)

	require.ErrorIs(t, fix.manager.Test(t.Context(), "sam", view.ID), ErrTooSoon)

	fix.now = fix.now.Add(testEvery)
	require.NoError(t, fix.manager.Test(t.Context(), "sam", view.ID))
	require.NoError(t, fix.manager.Test(t.Context(), "sam", "config-phone"))
	require.ErrorIs(t, fix.manager.Test(t.Context(), "sam", "missing"), ErrNotFound)

	assert.Contains(t, fix.store.audits, "notify-target-tested: team (gotify://127.0.0.1)")
}
