// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package util

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDaily covers the daily schedule. The job runs at the time of day. It
// runs again a day later. The schedule ends with its context.
func TestDaily(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var runs atomic.Int32

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})

		go func() {
			defer close(done)

			Daily(ctx, time.Now, time.UTC, func() (TimeOfDay, bool) { return TimeOfDay{Hour: 3, Minute: 0}, true },
				nil, func(context.Context) { runs.Add(1) })
		}()

		time.Sleep(3*time.Hour - time.Second)
		synctest.Wait()
		assert.Zero(t, runs.Load())

		time.Sleep(2 * time.Second)
		synctest.Wait()
		assert.Equal(t, int32(1), runs.Load())

		time.Sleep(24 * time.Hour)
		synctest.Wait()
		assert.Equal(t, int32(2), runs.Load())

		cancel()
		<-done
	})
}

// TestDailyChanged covers a time of day that changes. Unscheduled, the job
// waits. A change to 01:00 runs it at 01:00. A change back to unscheduled
// stops it.
func TestDailyChanged(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var (
			runs      atomic.Int32
			mu        sync.Mutex
			at        TimeOfDay
			scheduled bool
		)

		changed := make(chan struct{}, 1)
		set := func(next TimeOfDay, on bool) {
			mu.Lock()
			at, scheduled = next, on
			mu.Unlock()

			changed <- struct{}{}
		}

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})

		go func() {
			defer close(done)

			Daily(ctx, time.Now, time.UTC, func() (TimeOfDay, bool) {
				mu.Lock()
				defer mu.Unlock()

				return at, scheduled
			}, changed, func(context.Context) { runs.Add(1) })
		}()

		time.Sleep(48 * time.Hour)
		synctest.Wait()
		assert.Zero(t, runs.Load(), "unscheduled, the job waits")

		set(TimeOfDay{Hour: 1, Minute: 0}, true)
		time.Sleep(time.Hour + time.Second)
		synctest.Wait()
		assert.Equal(t, int32(1), runs.Load())

		set(TimeOfDay{}, false)
		time.Sleep(48 * time.Hour)
		synctest.Wait()
		assert.Equal(t, int32(1), runs.Load())

		cancel()
		<-done
	})
}

// TestTimeOfDayNext covers the next time of day. It is later today. Once that
// time has passed, it is tomorrow.
func TestTimeOfDayNext(t *testing.T) {
	t.Parallel()

	three := TimeOfDay{Hour: 3, Minute: 0}

	morning := time.Date(2026, time.October, 21, 1, 0, 0, 0, time.UTC)
	assert.Equal(t, time.Date(2026, time.October, 21, 3, 0, 0, 0, time.UTC), three.Next(morning, time.UTC))

	at := time.Date(2026, time.October, 21, 3, 0, 0, 0, time.UTC)
	assert.Equal(t, time.Date(2026, time.October, 22, 3, 0, 0, 0, time.UTC), three.Next(at, time.UTC))
}

// TestTimeOfDayText covers a time of day as text. It reads and writes as
// "HH:MM". Text that is not a time of day is refused.
func TestTimeOfDayText(t *testing.T) {
	t.Parallel()

	parsed, err := ParseTimeOfDay("04:30")
	require.NoError(t, err)
	assert.Equal(t, TimeOfDay{Hour: 4, Minute: 30}, parsed)
	assert.Equal(t, "04:30", parsed.String())

	encoded, err := json.Marshal(struct {
		At TimeOfDay `json:"at"`
	}{At: parsed})
	require.NoError(t, err)
	assert.JSONEq(t, `{"at":"04:30"}`, string(encoded))

	var decoded struct {
		At TimeOfDay `json:"at"`
	}

	require.NoError(t, json.Unmarshal(encoded, &decoded))
	assert.Equal(t, parsed, decoded.At)

	for _, bad := range []string{"", "24:00", "03:60", "off"} {
		_, err = ParseTimeOfDay(bad)
		require.ErrorIs(t, err, ErrTimeOfDay, bad)
	}

	require.ErrorIs(t, decoded.At.UnmarshalText([]byte("noon")), ErrTimeOfDay)
}
