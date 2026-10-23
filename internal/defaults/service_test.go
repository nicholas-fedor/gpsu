// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package defaults

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/store"
)

// logger collects warnings.
type logger struct {
	// warnings receives each warning's message.
	warnings chan string
}

// Debug discards a message.
func (logger) Debug(context.Context, string, ...any) {}

// Info discards a message.
func (logger) Info(context.Context, string, ...any) {}

// Warn records a message.
//
// Parameters:
//   - msg: the message.
func (l logger) Warn(_ context.Context, msg string, _ ...any) {
	l.warnings <- msg
}

// newService returns a service over a new store. The service runs under a
// cap on the longest override.
//
// Parameters:
//   - t: the test.
//   - longest: the cap.
//
// Returns:
//   - *Service: the service.
//   - *store.Store: its store.
//   - logger: its logger.
func newService(t *testing.T, longest time.Duration) (*Service, *store.Store, logger) {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	log := logger{warnings: make(chan string, 4)}

	return New(Config{
		Store: database, Now: func() time.Time { return time.Unix(1000, 0) }, Log: log, Longest: longest,
	}), database, log
}

// changed returns defaults that differ from the built-in ones in every
// field.
//
// Returns:
//   - Defaults: the defaults.
func changed() Defaults {
	return Defaults{
		Overrides: Overrides{
			Presets: []time.Duration{4 * time.Hour, 15 * time.Minute, time.Hour, time.Hour}, Start: time.Hour,
			Longest: 12 * time.Hour, HandAll: 4 * time.Hour,
		},
		Tokens:  Tokens{Lifetimes: []time.Duration{30 * day, day}, Start: day, Warning: 3 * day},
		Changed: false,
	}
}

// TestSaveAndReset covers an admin's changes. Before any, the built-in
// defaults apply. Saved changes apply at once and after a restart. The
// audit log records them. A reset undoes them.
func TestSaveAndReset(t *testing.T) {
	t.Parallel()

	service, database, _ := newService(t, day)

	got, err := service.Get(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Builtin(day), got)

	require.NoError(t, service.Save(t.Context(), "admin", changed()))

	overrides, err := service.Overrides(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []time.Duration{15 * time.Minute, time.Hour, 4 * time.Hour}, overrides.Presets,
		"the presets are sorted without repeats")

	service.Forget()

	overrides, err = service.Overrides(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 12*time.Hour, overrides.Longest, "the defaults survive a restart")
	assert.Equal(t, 4*time.Hour, overrides.HandAll)

	tokens, err := service.Tokens(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Tokens{Lifetimes: []time.Duration{day, 30 * day}, Start: day, Warning: 3 * day}, tokens)

	got, err = service.Get(t.Context())
	require.NoError(t, err)
	assert.True(t, got.Changed)

	require.NoError(t, service.Reset(t.Context(), "admin"))

	got, err = service.Get(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Builtin(day), got)

	events, err := database.Events(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, "defaults-reset", events[0].Action)
	assert.Equal(t, "defaults-change", events[1].Action)
	assert.Contains(t, events[1].Detail, "override presets 15 minutes, 1 hour, 4 hours")
}

// TestSaveRefuses covers defaults an admin may not pick. Each one is
// refused and leaves the defaults as they were.
func TestSaveRefuses(t *testing.T) {
	t.Parallel()

	service, _, _ := newService(t, day)

	for name, change := range map[string]func(*Defaults){
		"longest past the cap":  func(d *Defaults) { d.Overrides.Longest = 2 * day },
		"longest not a choice":  func(d *Defaults) { d.Overrides.Longest = 5 * time.Hour },
		"no presets":            func(d *Defaults) { d.Overrides.Presets = nil },
		"preset not a choice":   func(d *Defaults) { d.Overrides.Presets = []time.Duration{5 * time.Hour} },
		"preset past longest":   func(d *Defaults) { d.Overrides.Presets = []time.Duration{time.Hour, day} },
		"start not offered":     func(d *Defaults) { d.Overrides.Start = 2 * time.Hour },
		"hand all not a choice": func(d *Defaults) { d.Overrides.HandAll = 5 * time.Hour },
		"hand all past longest": func(d *Defaults) { d.Overrides.HandAll = day },
		"no lifetimes":          func(d *Defaults) { d.Tokens.Lifetimes = nil },
		"lifetime not a choice": func(d *Defaults) { d.Tokens.Lifetimes = []time.Duration{2 * day} },
		"token start":           func(d *Defaults) { d.Tokens.Start = 90 * day },
		"warning not a choice":  func(d *Defaults) { d.Tokens.Warning = 2 * day },
	} {
		defaults := changed()
		change(&defaults)
		require.ErrorIs(t, service.Save(t.Context(), "admin", defaults), ErrInvalid, name)
	}

	got, err := service.Get(t.Context())
	require.NoError(t, err)
	assert.False(t, got.Changed)
}

// TestLoadFitsLoweredCap covers stored defaults under a cap lowered since they
// were saved. Presets past the new cap are dropped. The longest override and the
// start fall within it.
func TestLoadFitsLoweredCap(t *testing.T) {
	t.Parallel()

	service, database, _ := newService(t, day)
	defaults := changed()
	defaults.Overrides.Longest, defaults.Overrides.Start = day, 4*time.Hour
	require.NoError(t, service.Save(t.Context(), "admin", defaults))

	lowered := New(Config{Store: database, Now: time.Now, Log: logger{warnings: nil}, Longest: 3 * time.Hour})

	overrides, err := lowered.Overrides(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Overrides{
		Presets: []time.Duration{15 * time.Minute, time.Hour}, Start: time.Hour, Longest: 3 * time.Hour,
		HandAll: 2 * time.Hour,
	}, overrides)
}

// TestLoadFillsMissing covers a row saved before handing all to the iDRAC had a
// duration. The duration takes its built-in value. The row's other choices still
// apply.
func TestLoadFillsMissing(t *testing.T) {
	t.Parallel()

	service, database, _ := newService(t, day)

	require.NoError(t, database.PutSetting(t.Context(), settingName,
		`{"overrides":{"presets":[3600000000000,14400000000000],"start":3600000000000,"longest":43200000000000},`+
			`"tokens":{"lifetimes":[604800000000000],"start":604800000000000,"warning":259200000000000}}`,
		time.Now(), "x"))

	got, err := service.Get(t.Context())
	require.NoError(t, err)
	assert.True(t, got.Changed)
	assert.Equal(t, []time.Duration{time.Hour, 4 * time.Hour}, got.Overrides.Presets)
	assert.Equal(t, builtinHandAll, got.Overrides.HandAll)
}

// TestLoadInvalid covers stored defaults that cannot be read. A warning is
// logged and the built-in defaults apply.
func TestLoadInvalid(t *testing.T) {
	t.Parallel()

	service, database, log := newService(t, day)

	require.NoError(t, database.PutSetting(t.Context(), settingName, `{"tokens":{"warning":5}}`, time.Now(), "x"))

	got, err := service.Get(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Builtin(day), got)
	assert.Equal(t, "Stored defaults are invalid, so the built-in ones apply", <-log.warnings)
}

// TestFailures covers a store that fails. Reads and changes report it.
func TestFailures(t *testing.T) {
	t.Parallel()

	service, database, _ := newService(t, day)
	require.NoError(t, database.Close())

	_, err := service.Get(t.Context())
	require.Error(t, err)

	_, err = service.Overrides(t.Context())
	require.Error(t, err)

	_, err = service.Tokens(t.Context())
	require.Error(t, err)

	require.Error(t, service.Save(t.Context(), "admin", changed()))
	require.Error(t, service.Reset(t.Context(), "admin"))
}
