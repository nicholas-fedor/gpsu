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

	// settings are the settings by name.
	settings map[string]string

	// mu guards the fields above.
	mu sync.Mutex
}

// Setting returns a setting.
//
// Parameters:
//   - ctx: unused.
//   - name: the setting's name.
//
// Returns:
//   - string: the document.
//   - error: [store.ErrNotFound] for a setting never kept.
func (m *memoryStore) Setting(_ context.Context, name string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	value, ok := m.settings[name]
	if !ok {
		return "", store.ErrNotFound
	}

	return value, nil
}

// PutSetting keeps a setting.
//
// Parameters:
//   - ctx: unused.
//   - name: the setting's name.
//   - value: the document.
//
// Returns:
//   - error: always nil.
func (m *memoryStore) PutSetting(_ context.Context, name, value string, _ time.Time, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.settings[name] = value

	return nil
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

// newManaged returns a loaded manager without targets. It holds the given
// keys when there are any.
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
	memory := &memoryStore{rows: nil, audits: nil, history: nil, settings: map[string]string{}, mu: sync.Mutex{}}
	fix := &managed{manager: nil, store: memory, gotify: fake, url: target.URL, now: time.Unix(1000, 0)}

	fix.manager = NewManager(ManagerConfig{
		Store: memory, Audit: memory, Notifier: notifier, Keys: keys, Log: log,
		Now: func() time.Time { return fix.now },
	})
	require.NoError(t, fix.manager.Load(t.Context()))

	return fix
}

// TestManagerReadOnly covers a manager without keys. It changes nothing.
func TestManagerReadOnly(t *testing.T) {
	t.Parallel()

	fix := newManaged(t, nil)

	assert.False(t, fix.manager.Editable())
	assert.Empty(t, fix.manager.List())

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
	assert.Len(t, fix.manager.List(), 1)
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
		"taken name":       {URL: fix.url, Name: "team", MinSeverity: SeverityInfo},
		"refused URL":      {URL: "nosuch://x", Name: "other", MinSeverity: SeverityInfo},
		"unknown severity": {URL: fix.url, Name: "other", MinSeverity: 9},
	} {
		_, err = fix.manager.Create(t.Context(), "sam", &draft)
		require.ErrorIs(t, err, ErrInvalid, name)
	}
}

// TestManagerUpdateDelete covers changing and removing a target. An empty URL
// keeps the URL it has. A disabled target receives nothing.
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
	require.Len(t, views, 2)
	assert.False(t, views[0].NeedsURL)
	assert.True(t, views[1].NeedsURL)
	assert.Contains(t, second.manager.cfg.Notifier.workers, "kept")
	assert.NotContains(t, second.manager.cfg.Notifier.workers, "lost")

	_, err := second.manager.Update(t.Context(), "sam", views[1].ID,
		&Draft{URL: "", Name: "lost", MinSeverity: SeverityInfo, Enabled: true})
	require.ErrorIs(t, err, ErrInvalid, "an enabled target needs its URL")

	view, err := second.manager.Update(t.Context(), "sam", views[1].ID,
		&Draft{URL: second.url, Name: "lost", MinSeverity: SeverityInfo, Enabled: true})
	require.NoError(t, err)
	assert.False(t, view.NeedsURL)
}

// TestManagerTest covers a test of a saved target. It reaches the target at
// once. A second test within ten seconds is refused. Each test is audited.
func TestManagerTest(t *testing.T) {
	t.Parallel()

	fix := newManaged(t, seal.NewKeyring(testKey(t, "k")))

	view, err := fix.manager.Create(t.Context(), "sam",
		&Draft{URL: fix.url, Name: "team", MinSeverity: SeverityCritical, Enabled: true})
	require.NoError(t, err)

	shown, err := fix.manager.Test(t.Context(), "sam", view.ID, &Draft{})
	require.NoError(t, err)
	assert.Equal(t, "gotify://127.0.0.1", shown)
	require.Len(t, fix.gotify.received(), 1)
	assert.Equal(t, "gpsu test notification", fix.gotify.received()[0].Title)
	assert.Contains(t, fix.gotify.received()[0].Message, "gpsu can send notifications to this target.")

	_, err = fix.manager.Test(t.Context(), "sam", view.ID, &Draft{})
	require.ErrorIs(t, err, ErrTooSoon)

	fix.now = fix.now.Add(testEvery)
	_, err = fix.manager.Test(t.Context(), "sam", view.ID, &Draft{})
	require.NoError(t, err)

	_, err = fix.manager.Test(t.Context(), "sam", "missing", &Draft{})
	require.ErrorIs(t, err, ErrNotFound)

	assert.Contains(t, fix.store.audits, "notify-target-tested: team (gotify://127.0.0.1)")
}

// TestManagerTestDraft covers a test of a URL before it is saved. A new URL
// reaches its target without a key and stores nothing. A new URL for a saved
// target is tested in place of the saved one. Each actor has an allowance
// of their own for unsaved URLs. A missing or refused URL is refused before
// it spends the allowance.
func TestManagerTestDraft(t *testing.T) {
	t.Parallel()

	fix := newManaged(t, nil)

	for name, draft := range map[string]Draft{
		"no URL":      {URL: "", Name: "phone"},
		"refused URL": {URL: "nosuch://x", Name: "phone"},
	} {
		_, err := fix.manager.Test(t.Context(), "sam", "", &draft)
		require.ErrorIs(t, err, ErrInvalid, name)
	}

	shown, err := fix.manager.Test(t.Context(), "sam", "", &Draft{URL: fix.url, Name: " phone "})
	require.NoError(t, err)
	assert.Equal(t, "gotify://127.0.0.1", shown)
	require.Len(t, fix.gotify.received(), 1)
	assert.Empty(t, fix.store.rows, "nothing is stored")
	assert.Contains(t, fix.store.audits, "notify-target-tested: phone (gotify://127.0.0.1)")

	_, err = fix.manager.Test(t.Context(), "sam", "", &Draft{URL: fix.url, Name: ""})
	require.ErrorIs(t, err, ErrTooSoon)

	_, err = fix.manager.Test(t.Context(), "alex", "", &Draft{URL: fix.url, Name: ""})
	require.NoError(t, err, "another actor has an allowance of their own")
	assert.Contains(t, fix.store.audits, "notify-target-tested: unsaved target (gotify://127.0.0.1)")

	keyed := newManaged(t, seal.NewKeyring(testKey(t, "k")))

	view, err := keyed.manager.Create(t.Context(), "sam",
		&Draft{URL: "gotify://203.0.113.9/Aabcdefghijklmn", Name: "team", MinSeverity: SeverityInfo, Enabled: false})
	require.NoError(t, err)

	shown, err = keyed.manager.Test(t.Context(), "sam", view.ID, &Draft{URL: keyed.url, Name: ""})
	require.NoError(t, err)
	assert.Equal(t, "gotify://127.0.0.1", shown, "the typed URL is tested in place of the saved one")
	assert.Len(t, keyed.gotify.received(), 1)
	assert.Contains(t, keyed.store.audits, "notify-target-tested: team (gotify://127.0.0.1)")
}

// TestManagerPolicy covers where targets may send. Before an admin sets it,
// every service and private networks are allowed. A saved policy applies at
// once and after a restart. The targets keep sending under it. A policy that
// would refuse a target or that names an unknown service is refused.
func TestManagerPolicy(t *testing.T) {
	t.Parallel()

	fix := newManaged(t, seal.NewKeyring(testKey(t, "k")))
	assert.Equal(t, Policy{Services: nil, AllowPrivate: true, AllowLoopback: true}, fix.manager.Policy())

	_, err := fix.manager.Create(t.Context(), "sam",
		&Draft{URL: fix.url, Name: "team", MinSeverity: SeverityInfo, Enabled: true})
	require.NoError(t, err)

	for name, refused := range map[string]Policy{
		"refuses a target": {Services: []string{"ntfy"}, AllowPrivate: true, AllowLoopback: false},
		"unknown service":  {Services: []string{"gotify", "nosuch"}, AllowPrivate: true, AllowLoopback: false},
	} {
		require.ErrorIs(t, fix.manager.SavePolicy(t.Context(), "sam", refused), ErrInvalid, name)
	}

	saved := Policy{Services: []string{"gotify", "ntfy"}, AllowPrivate: false, AllowLoopback: false}
	require.NoError(t, fix.manager.SavePolicy(t.Context(), "sam", saved))

	policy := fix.manager.Policy()
	assert.Equal(t, []string{"gotify", "ntfy"}, policy.Services)
	assert.False(t, policy.AllowPrivate)
	assert.True(t, policy.AllowLoopback, "admins cannot change the loopback permission")
	assert.JSONEq(t, `{"services":["gotify","ntfy"],"allowPrivate":false}`,
		fix.store.settings[policySetting])
	assert.Contains(t, fix.store.audits, "notify-policy-changed: private networks disabled · gotify, ntfy")
	assert.True(t, fix.manager.cfg.Notifier.workers["team"].sender.policy.equal(&policy),
		"the target sends under the new policy")

	restarted := NewManager(ManagerConfig{
		Store: fix.store, Audit: fix.store, Notifier: fix.manager.cfg.Notifier, Keys: fix.manager.cfg.Keys,
		Log: fix.manager.cfg.Log, Now: time.Now,
	})
	require.NoError(t, restarted.Load(t.Context()))
	assert.Equal(t, policy, restarted.Policy(), "the policy survives a restart")
}

// TestManagerPolicyReads covers a stored policy that does not read. It is
// logged and the default policy applies.
func TestManagerPolicyReads(t *testing.T) {
	t.Parallel()

	fix := newManaged(t, nil)

	for _, value := range []string{`[`, `{"services":["nosuch"]}`} {
		fix.store.settings[policySetting] = value
		require.NoError(t, fix.manager.Load(t.Context()))
		assert.Equal(t, DefaultPolicy().Services, fix.manager.Policy().Services, value)
		assert.True(t, fix.manager.Policy().AllowPrivate, value)
	}
}
