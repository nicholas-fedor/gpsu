// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/store"
)

// emptyStore is a store with nothing in it, whose snapshots can be made to
// fail.
type emptyStore struct {
	// failing makes every snapshot fail.
	failing atomic.Bool
}

// counter counts the warnings it is given.
type counter struct {
	discard

	// warnings counts them.
	warnings atomic.Int32
}

// Restore restores nothing.
//
// Returns:
//   - error: nil.
func (*emptyStore) Restore(context.Context, *store.Snapshot, store.Sections) error {
	return nil
}

// Schema returns the first schema version.
//
// Returns:
//   - int: 1.
func (*emptyStore) Schema() int {
	return 1
}

// Snapshot returns an empty state, or fails when the store is failing.
//
// Returns:
//   - store.Snapshot: the state.
//   - error: a failure when the store is failing.
func (e *emptyStore) Snapshot(context.Context) (store.Snapshot, error) {
	if e.failing.Load() {
		return store.Snapshot{}, errors.New("database gone")
	}

	return store.Snapshot{}, nil
}

// Warn counts a warning.
func (c *counter) Warn(context.Context, string, ...any) {
	c.warnings.Add(1)
}

// TestRun covers the daily schedule. A backup is made at the time of day,
// then again a day later. A failure is logged and the schedule goes on. The
// schedule ends with its context.
func TestRun(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		empty, log := &emptyStore{}, &counter{}
		service := New(Config{
			Store: empty, Audit: nil, Log: log, Now: time.Now, Dir: filepath.Join(t.TempDir(), "backups"),
			Version: "test", Caches: nil, Keep: 10,
		})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})

		go func() {
			defer close(done)

			service.Run(ctx, 3, 0, time.UTC)
		}()

		time.Sleep(3*time.Hour + time.Second)
		synctest.Wait()

		backups, err := service.List()
		require.NoError(t, err)
		assert.Len(t, backups, 1)

		empty.failing.Store(true)
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		assert.Equal(t, int32(1), log.warnings.Load())

		empty.failing.Store(false)
		time.Sleep(24 * time.Hour)
		synctest.Wait()

		backups, err = service.List()
		require.NoError(t, err)
		assert.Len(t, backups, 2)

		cancel()
		<-done
	})
}

// TestNextRun covers the next time of day: later today, or tomorrow once it
// has passed.
func TestNextRun(t *testing.T) {
	t.Parallel()

	morning := time.Date(2026, time.October, 21, 2, 0, 0, 0, time.UTC)
	assert.Equal(t, time.Date(2026, time.October, 21, 3, 0, 0, 0, time.UTC), nextRun(morning, 3, 0, time.UTC))

	at := time.Date(2026, time.October, 21, 3, 0, 0, 0, time.UTC)
	assert.Equal(t, time.Date(2026, time.October, 22, 3, 0, 0, 0, time.UTC), nextRun(at, 3, 0, time.UTC))
}
