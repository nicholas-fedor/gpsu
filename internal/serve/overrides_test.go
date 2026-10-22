// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// TestServeRestoresOverride covers an override stored before a restart: the
// daemon applies it, and the fans run at its speed.
func TestServeRestoresOverride(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")

	past, err := store.Open(t.Context(), store.DriverSQLite, cfg.Store.Path)
	require.NoError(t, err)
	require.NoError(t, past.SaveOverride(t.Context(), "a", &control.Override{
		Expires: time.Now().Add(time.Hour), Actor: "admin", Kind: control.OverrideFixed, Percent: 40,
	}))
	require.NoError(t, past.SaveOverride(t.Context(), "gone", &control.Override{
		Expires: time.Now().Add(time.Hour), Actor: "admin", Kind: control.OverrideAuto, Percent: 0,
	}))
	require.NoError(t, past.Close())

	ctx, cancel := context.WithCancel(t.Context())
	result := fix.start(ctx, cfg)

	require.Eventually(t, func() bool { return fix.sessions["a"].Fans().Speed == 40 }, 5*time.Second, time.Millisecond)

	cancel()
	require.NoError(t, <-result)
}

// TestOverrideBook covers setting an override, reading it, and clearing it. It also
// covers refusing one for an unknown server or one that cannot apply.
func TestOverrideBook(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")

	past, err := store.Open(t.Context(), store.DriverSQLite, cfg.Store.Path)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, past.Close()) })

	controller, err := control.New(&cfg.Targets[0].Control, fix.sessions["a"], logger{}, recorders(nil))
	require.NoError(t, err)

	now := time.Now()
	book := &overrideBook{
		store: past, now: func() time.Time { return now }, controllers: map[string]*control.Controller{"a": controller},
	}
	override := control.Override{Expires: now.Add(time.Hour), Actor: "admin", Kind: control.OverrideAuto, Percent: 0}

	require.NoError(t, book.Set(t.Context(), "a", &override))
	assert.Equal(t, &override, book.Get("a"))

	stored, err := past.Overrides(t.Context(), now)
	require.NoError(t, err)
	assert.Contains(t, stored, "a")

	now = now.Add(2 * time.Hour)
	assert.Nil(t, book.Get("a"), "an expired override is not shown")

	require.NoError(t, book.Clear(t.Context(), "a"))
	assert.Nil(t, controller.Override())

	require.ErrorIs(t, book.Set(t.Context(), "b", &override), errUnknownServer)
	require.ErrorIs(t, book.Clear(t.Context(), "b"), errUnknownServer)
	assert.Nil(t, book.Get("b"))

	override.Kind = "loud"
	require.ErrorIs(t, book.Set(t.Context(), "a", &override), control.ErrOverride)
}
