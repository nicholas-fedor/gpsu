// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package signin

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/store"
)

// discard drops what the service logs.
type discard struct{}

// Warn drops a message.
func (discard) Warn(context.Context, string, ...any) {}

// newService returns a service over a new store at a fixed time.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *Service: the service.
//   - *store.Store: its store.
//   - time.Time: the service's time.
func newService(t *testing.T) (*Service, *store.Store, time.Time) {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	now := time.UnixMilli(10_000_000_000)

	return New(Config{Store: database, Log: discard{}, Now: func() time.Time { return now }}), database, now
}

// TestSaveAndReset covers changing the limits. Unset limits keep their
// defaults. Saved limits are kept and read back. Invalid limits change
// nothing. A reset returns every limit to its default.
func TestSaveAndReset(t *testing.T) {
	t.Parallel()

	service, database, _ := newService(t)

	limits, err := service.Limits(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Defaults(), limits)

	set := Limits{IdleTimeout: 2 * time.Hour, Failures: 3}
	require.NoError(t, service.Save(t.Context(), "local:nick", &set))

	stored, err := database.Setting(t.Context(), settingName)
	require.NoError(t, err)
	assert.JSONEq(t, `{"idleTimeout":"2h","failures":"3"}`, stored)

	reread := New(Config{Store: database, Log: discard{}, Now: nil})

	got, err := reread.Set(t.Context())
	require.NoError(t, err)
	assert.Equal(t, set, got)

	limits, err = reread.Limits(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 2*time.Hour, limits.IdleTimeout)
	assert.Equal(t, defaultSessionLength, limits.SessionLength)

	require.ErrorIs(t, service.Save(t.Context(), "local:nick", &Limits{IdleTimeout: time.Second}), ErrInvalid)

	got, err = service.Set(t.Context())
	require.NoError(t, err)
	assert.Equal(t, set, got, "invalid limits change nothing")

	require.NoError(t, service.Reset(t.Context(), "local:nick"))

	limits, err = service.Limits(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Defaults(), limits)

	events, err := database.Events(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, actionReset, events[0].Action)
	assert.Equal(t, actionSaved, events[1].Action)
}

// TestSaveEndsLogins covers a shorter limit. A browser login past its new
// end ends at once. A command-line login keeps its own end.
func TestSaveEndsLogins(t *testing.T) {
	t.Parallel()

	service, database, now := newService(t)

	_, _, err := database.SeeUser(t.Context(), store.Sighting{Subject: "u", Name: "", Email: "", GroupRole: "viewer"},
		now)
	require.NoError(t, err)

	created := now.Add(-3 * time.Hour)
	require.NoError(t, database.CreateLogin(t.Context(), &store.Login{
		Created: created, LastSeen: created, Expires: created.Add(defaultIdleTimeout), ID: "web", Subject: "u",
		Kind: store.LoginBrowser,
	}))
	require.NoError(t, database.CreateLogin(t.Context(), &store.Login{
		Created: created, LastSeen: created, Expires: created.Add(30 * 24 * time.Hour), ID: "cli", Subject: "u",
		Kind: store.LoginCLI,
	}))

	require.NoError(t, service.Save(t.Context(), "local:nick", &Limits{IdleTimeout: time.Hour}))

	web, _, err := database.Login(t.Context(), "web")
	require.NoError(t, err)
	assert.Equal(t, created.Add(time.Hour), web.Expires)
	assert.True(t, web.Expires.Before(now), "the browser login ended")

	cli, _, err := database.Login(t.Context(), "cli")
	require.NoError(t, err)
	assert.Equal(t, created.Add(30*24*time.Hour), cli.Expires)
}

// TestStartAndForget covers applying the limits at startup and after a
// restore. Limits stored while gpsu was stopped hold at once. A stored
// document that does not read fails the start.
func TestStartAndForget(t *testing.T) {
	t.Parallel()

	service, database, now := newService(t)

	_, err := service.Limits(t.Context())
	require.NoError(t, err)

	require.NoError(t, database.PutSetting(t.Context(), settingName, `{"failures":"7"}`, now, "x"))

	limits, err := service.Limits(t.Context())
	require.NoError(t, err)
	assert.Equal(t, defaultFailures, limits.Failures, "the limits are cached")

	service.Forget()

	limits, err = service.Limits(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 7, limits.Failures)

	for _, broken := range []string{"{", `{"idleTimeout":"soon"}`} {
		require.NoError(t, database.PutSetting(t.Context(), settingName, broken, now, "x"))
		service.Forget()
		require.Error(t, service.Start(t.Context()), broken)
	}
}
