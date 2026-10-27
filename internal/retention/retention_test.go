// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package retention

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/store"
)

// logger counts the warnings it is given.
type logger struct {
	// warnings counts them.
	warnings *int
}

// Debug discards a message.
func (logger) Debug(context.Context, string, ...any) {}

// Info discards a message.
func (logger) Info(context.Context, string, ...any) {}

// Warn counts a warning.
func (l logger) Warn(context.Context, string, ...any) {
	*l.warnings++
}

// newService returns a service over a new store.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *Service: the service.
//   - *store.Store: its store.
//   - *int: counts its warnings.
func newService(t *testing.T) (*Service, *store.Store, *int) {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	warnings := new(int)

	return New(Config{Store: database, Log: logger{warnings: warnings}, Now: time.Now}), database, warnings
}

// TestSave covers the retention an admin sets. Before any, every reading
// stays 14 days and the summaries 400 days. A saved retention applies at
// once and after a restart. The audit log records it.
func TestSave(t *testing.T) {
	t.Parallel()

	service, database, _ := newService(t)

	kept, err := service.Retention(t.Context())
	require.NoError(t, err)
	assert.Equal(t, store.Retention{Raw: 14 * day, Rollup: 400 * day}, kept)

	saved := store.Retention{Raw: 3 * day, Rollup: 730 * day}
	require.NoError(t, service.Save(t.Context(), "nick", saved))

	kept, err = service.Retention(t.Context())
	require.NoError(t, err)
	assert.Equal(t, saved, kept)

	value, err := database.Setting(t.Context(), settingName)
	require.NoError(t, err)
	assert.JSONEq(t, `{"raw":"72h","rollup":"17520h"}`, value)

	restarted := New(Config{Store: database, Log: logger{warnings: new(int)}, Now: time.Now})

	kept, err = restarted.Retention(t.Context())
	require.NoError(t, err)
	assert.Equal(t, saved, kept, "the retention survives a restart")

	events, err := database.Events(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, "history-retention-saved", events[0].Action)
	assert.Equal(t, "readings 3 days · summaries 730 days", events[0].Detail)
}

// TestSaveRefuses covers retentions that are not choices. Each is refused
// and the retention stays as it was.
func TestSaveRefuses(t *testing.T) {
	t.Parallel()

	service, _, _ := newService(t)

	for name, refused := range map[string]store.Retention{
		"raw":    {Raw: 5 * day, Rollup: 400 * day},
		"rollup": {Raw: 14 * day, Rollup: 10 * day},
	} {
		require.ErrorIs(t, service.Save(t.Context(), "nick", refused), ErrInvalid, name)
	}

	kept, err := service.Retention(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Default(), kept)
}

// TestRetentionReads covers a stored retention that does not read. It is
// logged and the default applies. After a restore, Forget reads the
// retention again.
func TestRetentionReads(t *testing.T) {
	t.Parallel()

	service, database, warnings := newService(t)

	for _, value := range []string{`{"raw":"soon","rollup":"9600h"}`, `{"raw":"5h","rollup":"9600h"}`, `[`} {
		require.NoError(t, database.PutSetting(t.Context(), settingName, value, time.Now(), "x"))
		service.Forget()

		kept, err := service.Retention(t.Context())
		require.NoError(t, err)
		assert.Equal(t, Default(), kept, value)
	}

	assert.Equal(t, 3, *warnings)

	require.NoError(t, database.PutSetting(t.Context(), settingName, `{"raw":"720h","rollup":"2160h"}`,
		time.Now(), "x"))
	service.Forget()

	kept, err := service.Retention(t.Context())
	require.NoError(t, err)
	assert.Equal(t, store.Retention{Raw: 30 * day, Rollup: 90 * day}, kept)
}

// TestText covers a retention as text. It writes whole hours. Text that
// does not read is refused.
func TestText(t *testing.T) {
	t.Parallel()

	text := TextOf(Default())
	assert.Equal(t, Text{Raw: "336h", Rollup: "9600h"}, text)

	kept, err := text.Retention()
	require.NoError(t, err)
	assert.Equal(t, Default(), kept)

	_, err = Text{Raw: "two weeks", Rollup: "9600h"}.Retention()
	require.ErrorIs(t, err, ErrInvalid)
}

// TestOffered covers the choices. The longest reading choice is no longer
// than the shortest summary choice. Changing the result leaves the next
// call's choices as they were.
func TestOffered(t *testing.T) {
	t.Parallel()

	choices := Offered()
	assert.LessOrEqual(t, choices.Raw[len(choices.Raw)-1], choices.Rollup[0])
	assert.Contains(t, choices.Raw, Default().Raw)
	assert.Contains(t, choices.Rollup, Default().Rollup)

	choices.Raw[0] = 0
	assert.Equal(t, day, Offered().Raw[0])
}
