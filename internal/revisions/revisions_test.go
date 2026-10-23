// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package revisions

import (
	"context"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// server is the one server the tests control.
const server = "r730xd"

// now is the fixed current time of the tests.
var now = time.Unix(1_000_000, 0)

// admin and viewer are actors of the tests.
var (
	// admin may change curves.
	admin = Actor{Subject: "nick", Role: auth.RoleAdmin}

	// viewer may not.
	viewer = Actor{Subject: "sam", Role: auth.RoleViewer}
)

// configured is the server's configured curve.
var configured = curve.Curve{{Temp: 40, Percent: 10}, {Temp: 70, Percent: 60}}

// quiet is a valid replacement curve.
var quiet = curve.Curve{{Temp: 45, Percent: 10}, {Temp: 72, Percent: 50}}

// applier records the curves the controllers run. Like a controller, it
// refuses a curve that starts at or past 75 degrees.
type applier struct {
	// running is each server's curve, or nil for the configured one.
	running map[string]curve.Curve

	// mu guards running.
	mu sync.Mutex
}

// logger collects warnings.
type logger struct {
	// warnings receives each warning's message.
	warnings chan string
}

// SetCurve records a server's curve.
//
// Parameters:
//   - name: the server's name.
//   - replacement: the curve, or nil.
//
// Returns:
//   - error: [control.ErrCurve] for a curve that starts too hot.
func (a *applier) SetCurve(name string, replacement curve.Curve) error {
	if replacement != nil && replacement[0].Temp >= 75 {
		return control.ErrCurve
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.running[name] = replacement

	return nil
}

// runs returns a server's curve.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - curve.Curve: the curve, or nil for the configured one.
func (a *applier) runs(name string) curve.Curve {
	a.mu.Lock()
	defer a.mu.Unlock()

	return a.running[name]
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

// fixture is a service over a new store and what it uses.
type fixture struct {
	// service is the service.
	service *Service

	// database is its store.
	database *store.Store

	// controllers are its controllers.
	controllers *applier

	// log is its logger.
	log logger
}

// configuredCurves are each server's configured curve by name.
type configuredCurves map[string]curve.Curve

// Configured returns a server's configured curve.
//
// Parameters:
//   - server: the server's name.
//
// Returns:
//   - curve.Curve: the curve.
//   - bool: false for an unknown server.
func (c configuredCurves) Configured(server string) (curve.Curve, bool) {
	found, ok := c[server]

	return found, ok
}

// Names returns every server's name in order.
//
// Returns:
//   - []string: the names.
func (c configuredCurves) Names() []string {
	return slices.Sorted(maps.Keys(c))
}

// newService returns a service over a new store.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *fixture: the service and what it uses.
func newService(t *testing.T) *fixture {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })

	controllers := &applier{running: map[string]curve.Curve{}, mu: sync.Mutex{}}
	log := logger{warnings: make(chan string, 4)}

	return &fixture{
		service: New(Config{
			Store: database, Apply: controllers, Servers: configuredCurves{server: configured},
			Now: func() time.Time { return now }, Log: log,
		}),
		database: database, controllers: controllers, log: log,
	}
}

// TestGet covers a server's view. Before any change, it runs the configured
// curve with no history. A server gpsu does not control is unknown.
func TestGet(t *testing.T) {
	t.Parallel()

	f := newService(t)

	view, err := f.service.Get(t.Context(), server)
	require.NoError(t, err)
	assert.Equal(t, configured, view.Active)
	assert.Equal(t, configured, view.Configured)
	assert.Empty(t, view.Revisions)
	assert.Zero(t, view.State.RevisionID)

	_, err = f.service.Get(t.Context(), "r720")
	require.ErrorIs(t, err, ErrUnknownServer)
}

// TestSave covers saving a revision. It runs at once and is stored with its
// reason. The audit log records it. Only an admin may save. A curve the
// controller refuses is stored nowhere.
func TestSave(t *testing.T) {
	t.Parallel()

	f := newService(t)

	revision, err := f.service.Save(t.Context(), admin, server, quiet, "quieter at idle")
	require.NoError(t, err)
	assert.Equal(t, quiet, f.controllers.runs(server))

	view, err := f.service.Get(t.Context(), server)
	require.NoError(t, err)
	assert.Equal(t, quiet, view.Active)
	assert.Equal(t, revision.ID, view.State.RevisionID)
	assert.Equal(t, []store.Revision{revision}, view.Revisions)

	_, err = f.service.Save(t.Context(), viewer, server, quiet, "")
	require.ErrorIs(t, err, ErrForbidden)

	_, err = f.service.Save(t.Context(), admin, server, curve.Curve{{Temp: 80, Percent: 10}}, "too hot")
	require.ErrorIs(t, err, ErrInvalid)

	_, err = f.service.Save(t.Context(), admin, "r720", quiet, "")
	require.ErrorIs(t, err, ErrUnknownServer)

	view, err = f.service.Get(t.Context(), server)
	require.NoError(t, err)
	assert.Len(t, view.Revisions, 1, "nothing refused was stored")

	events, err := f.database.Events(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, ActionSave, events[0].Action)
	assert.Equal(t, "revision 1: quieter at idle", events[0].Detail)
}

// TestRollback covers running an earlier revision and going back to the
// configured curve. A revision of another server is not found. Neither is one
// that does not exist.
func TestRollback(t *testing.T) {
	t.Parallel()

	f := newService(t)

	first, err := f.service.Save(t.Context(), admin, server, quiet, "first")
	require.NoError(t, err)

	_, err = f.service.Save(t.Context(), admin, server, configured, "second")
	require.NoError(t, err)

	require.NoError(t, f.service.Rollback(t.Context(), admin, server, first.ID))
	assert.Equal(t, quiet, f.controllers.runs(server))

	require.NoError(t, f.service.Rollback(t.Context(), admin, server, 0))
	assert.Nil(t, f.controllers.runs(server))

	view, err := f.service.Get(t.Context(), server)
	require.NoError(t, err)
	assert.Zero(t, view.State.RevisionID)
	assert.Equal(t, configured, view.Active)

	other := store.Revision{Created: now, Server: "r720", Author: "nick", Reason: "x", Curve: quiet, ID: 0}
	require.NoError(t, f.database.AddRevision(t.Context(), &other))

	require.ErrorIs(t, f.service.Rollback(t.Context(), admin, server, other.ID), ErrNotFound)
	require.ErrorIs(t, f.service.Rollback(t.Context(), admin, server, other.ID+1), ErrNotFound)
	require.ErrorIs(t, f.service.Rollback(t.Context(), viewer, server, 0), ErrForbidden)

	events, err := f.database.Events(t.Context(), 1)
	require.NoError(t, err)
	assert.Equal(t, "the configured curve", events[0].Detail)
}

// TestPin covers pinning and unpinning a curve. Each is recorded. Only an
// admin may do either.
func TestPin(t *testing.T) {
	t.Parallel()

	f := newService(t)

	require.NoError(t, f.service.Pin(t.Context(), admin, server))

	view, err := f.service.Get(t.Context(), server)
	require.NoError(t, err)
	assert.True(t, view.State.Pinned)
	assert.Equal(t, "nick", view.State.UpdatedBy)

	require.NoError(t, f.service.Unpin(t.Context(), admin, server))

	view, err = f.service.Get(t.Context(), server)
	require.NoError(t, err)
	assert.False(t, view.State.Pinned)

	require.ErrorIs(t, f.service.Pin(t.Context(), viewer, server), ErrForbidden)

	events, err := f.database.Events(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, ActionUnpin, events[0].Action)
	assert.Equal(t, ActionPin, events[1].Action)
}

// TestLearn covers turning learning on and off. It starts off. Each change
// is recorded. Only an admin may make either.
func TestLearn(t *testing.T) {
	t.Parallel()

	f := newService(t)

	view, err := f.service.Get(t.Context(), server)
	require.NoError(t, err)
	assert.False(t, view.State.Learning)

	require.NoError(t, f.service.Learn(t.Context(), admin, server))

	view, err = f.service.Get(t.Context(), server)
	require.NoError(t, err)
	assert.True(t, view.State.Learning)

	require.NoError(t, f.service.Unlearn(t.Context(), admin, server))

	view, err = f.service.Get(t.Context(), server)
	require.NoError(t, err)
	assert.False(t, view.State.Learning)

	require.ErrorIs(t, f.service.Learn(t.Context(), viewer, server), ErrForbidden)

	events, err := f.database.Events(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, ActionUnlearn, events[0].Action)
	assert.Equal(t, ActionLearn, events[1].Action)
}

// TestLearned covers a revision learning proposes. It does nothing while learning
// is off or while the curve is pinned. Once learning is on, the revision runs and
// is stored as gpsu's. A curve the controller refuses is stored nowhere.
func TestLearned(t *testing.T) {
	t.Parallel()

	f := newService(t)

	_, stored, err := f.service.Learned(t.Context(), server, quiet, "learned")
	require.NoError(t, err)
	assert.False(t, stored, "learning is off")

	require.NoError(t, f.service.Learn(t.Context(), admin, server))
	require.NoError(t, f.service.Pin(t.Context(), admin, server))

	_, stored, err = f.service.Learned(t.Context(), server, quiet, "learned")
	require.NoError(t, err)
	assert.False(t, stored, "the curve is pinned")

	require.NoError(t, f.service.Unpin(t.Context(), admin, server))

	revision, stored, err := f.service.Learned(t.Context(), server, quiet, "quieter at idle")
	require.NoError(t, err)
	assert.True(t, stored)
	assert.Equal(t, store.ActorDaemon, revision.Author)
	assert.Equal(t, quiet, f.controllers.runs(server))

	_, _, err = f.service.Learned(t.Context(), server, curve.Curve{{Temp: 80, Percent: 10}}, "too hot")
	require.ErrorIs(t, err, ErrInvalid)

	_, _, err = f.service.Learned(t.Context(), "r720", quiet, "")
	require.ErrorIs(t, err, ErrUnknownServer)

	events, err := f.database.Events(t.Context(), 1)
	require.NoError(t, err)
	assert.Equal(t, ActionLearned, events[0].Action)
	assert.Equal(t, store.ActorDaemon, events[0].Actor)

	require.NoError(t, f.database.Close())

	_, _, err = f.service.Learned(t.Context(), server, quiet, "")
	require.Error(t, err)
}

// TestApply covers running each server's chosen revision. That happens when the
// daemon starts or a restore replaces the curves. A revision the controller
// refuses is logged. The server keeps the curve it runs.
func TestApply(t *testing.T) {
	t.Parallel()

	f := newService(t)

	revision := store.Revision{Created: now, Server: server, Author: "nick", Reason: "x", Curve: quiet, ID: 0}
	require.NoError(t, f.database.AddRevision(t.Context(), &revision))
	require.NoError(t, f.database.SetCurveState(t.Context(), &store.CurveState{
		Updated: now, Server: server, UpdatedBy: "nick", RevisionID: revision.ID,
	}))

	f.service.Apply(t.Context())
	assert.Equal(t, quiet, f.controllers.runs(server))

	hot := store.Revision{
		Created: now, Server: server, Author: "nick", Reason: "x", Curve: curve.Curve{{Temp: 80, Percent: 10}},
	}
	require.NoError(t, f.database.AddRevision(t.Context(), &hot))
	require.NoError(t, f.database.SetCurveState(t.Context(), &store.CurveState{
		Updated: now, Server: server, UpdatedBy: "nick", RevisionID: hot.ID,
	}))

	f.service.Forget()
	assert.Equal(t, quiet, f.controllers.runs(server), "the refused revision does not run")
	assert.Equal(t, "Running a server's chosen curve failed", <-f.log.warnings)
}

// TestSaveUnstored covers a revision the store cannot keep. The controller goes
// back to the curve it ran before. It never runs an unsaved curve.
func TestSaveUnstored(t *testing.T) {
	t.Parallel()

	f := newService(t)

	first, err := f.service.Save(t.Context(), admin, server, quiet, "first")
	require.NoError(t, err)

	_, err = f.service.Save(t.Context(), admin, server, curve.Curve{{Temp: 45, Percent: math.NaN()}}, "unstorable")
	require.Error(t, err)
	assert.Equal(t, quiet, f.controllers.runs(server))

	view, err := f.service.Get(t.Context(), server)
	require.NoError(t, err)
	assert.Equal(t, first.ID, view.State.RevisionID)
}

// TestStoreFails covers a store that is gone. Reads and changes fail. A failed
// save leaves the controller running what it ran.
func TestStoreFails(t *testing.T) {
	t.Parallel()

	f := newService(t)
	require.NoError(t, f.database.Close())

	_, err := f.service.Get(t.Context(), server)
	require.Error(t, err)

	_, err = f.service.Save(t.Context(), admin, server, quiet, "")
	require.Error(t, err)

	require.Error(t, f.service.Rollback(t.Context(), admin, server, 0))
	require.Error(t, f.service.Pin(t.Context(), admin, server))

	f.service.Apply(t.Context())
	assert.Equal(t, "Running a server's chosen curve failed", <-f.log.warnings)
	assert.Nil(t, f.controllers.runs(server))
}
