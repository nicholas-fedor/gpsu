// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// emptyStore is a store with nothing in it. Its snapshots can be made to fail.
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

// Owner returns no owner.
//
// Returns:
//   - string: "".
//   - error: nil.
func (*emptyStore) Owner(context.Context) (string, error) {
	return "", nil
}

// Restore restores nothing.
//
// Returns:
//   - error: nil.
func (*emptyStore) Restore(context.Context, string, *store.Snapshot, store.Sections) error {
	return nil
}

// Schema returns the first schema version.
//
// Returns:
//   - int: 1.
func (*emptyStore) Schema() int {
	return 1
}

// Snapshot returns an empty state or fails when the store is failing.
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

// TestRun covers the daily schedule. A backup is made at the time of day.
// Another follows a day later. A failure is logged and the schedule goes on.
// A new plan applies at once. Without a daily backup, none is made. The
// schedule ends with its context.
func TestRun(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		empty, log := &emptyStore{}, &counter{}
		failures := 0
		plans := NewPlanner(PlannerConfig{Store: memorySettings(), Audit: discardAudit{}, Log: log, Now: time.Now})
		service := New(Config{
			Store: empty, Audit: nil, Log: log, Now: time.Now, Dir: filepath.Join(t.TempDir(), "backups"),
			Version: "test", Plans: plans, Caches: nil, Failed: func(error) { failures++ },
		})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})

		go func() {
			defer close(done)

			service.Run(ctx, time.UTC)
		}()

		time.Sleep(3*time.Hour + time.Second)
		synctest.Wait()
		assert.Len(t, listed(t, service), 1)

		empty.failing.Store(true)
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		assert.Equal(t, int32(1), log.warnings.Load())
		assert.Equal(t, 1, failures, "the failure is passed on")

		empty.failing.Store(false)
		require.NoError(t, plans.Save(t.Context(), "nick", Plan{
			At: util.TimeOfDay{Hour: 5, Minute: 0}, Keep: 14, Daily: true,
		}))
		time.Sleep(2*time.Hour + time.Second)
		synctest.Wait()
		assert.Len(t, listed(t, service), 2, "the new time of day applies the same day")

		require.NoError(t, plans.Save(t.Context(), "nick", Plan{
			At: util.TimeOfDay{Hour: 5, Minute: 0}, Keep: 14, Daily: false,
		}))
		time.Sleep(48 * time.Hour)
		synctest.Wait()
		assert.Len(t, listed(t, service), 2, "without a daily backup, none is made")

		cancel()
		<-done
	})
}

// TestRunNotWritten covers a daily backup that can't be written. It is logged once
// and passed on.
func TestRunNotWritten(t *testing.T) {
	t.Parallel()

	blocker := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(blocker, nil, filePerm))

	synctest.Test(t, func(t *testing.T) {
		log := &counter{}
		plans := NewPlanner(PlannerConfig{Store: memorySettings(), Audit: discardAudit{}, Log: log, Now: time.Now})

		var failures []error

		service := New(Config{
			Store: &emptyStore{}, Audit: nil, Log: log, Now: time.Now, Dir: filepath.Join(blocker, "backups"),
			Version: "test", Plans: plans, Caches: nil, Failed: func(err error) { failures = append(failures, err) },
		})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})

		go func() {
			defer close(done)

			service.Run(ctx, time.UTC)
		}()

		time.Sleep(3*time.Hour + time.Second)
		cancel()
		<-done

		require.Len(t, failures, 1)
		require.ErrorIs(t, failures[0], ErrNotWritten)
		assert.Equal(t, int32(1), log.warnings.Load())
	})
}

// listed lists the service's backups.
//
// Parameters:
//   - t: the test.
//   - service: the service.
//
// Returns:
//   - []Backup: the backups.
func listed(t *testing.T, service *Service) []Backup {
	t.Helper()

	backups, err := service.List()
	require.NoError(t, err)

	return backups
}
