// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package util

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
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

			Daily(ctx, time.Now, 3, 0, time.UTC, func(context.Context) { runs.Add(1) })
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

// TestNextDaily covers the next time of day. It is later today. Once that
// time has passed, it is tomorrow.
func TestNextDaily(t *testing.T) {
	t.Parallel()

	morning := time.Date(2026, time.October, 21, 1, 0, 0, 0, time.UTC)
	assert.Equal(t, time.Date(2026, time.October, 21, 3, 0, 0, 0, time.UTC), NextDaily(morning, 3, 0, time.UTC))

	at := time.Date(2026, time.October, 21, 3, 0, 0, 0, time.UTC)
	assert.Equal(t, time.Date(2026, time.October, 22, 3, 0, 0, 0, time.UTC), NextDaily(at, 3, 0, time.UTC))
}
