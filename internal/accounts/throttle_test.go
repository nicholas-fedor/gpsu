// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package accounts

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/signin"
)

// TestThrottleWait covers the wait of a username after failures. Within
// the free failures it may try at once. After them the wait the limits give
// runs down from its latest failure. Failures are forgotten a day after the
// latest.
func TestThrottleWait(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, time.October, 22, 12, 0, 0, 0, time.UTC)
	limits := signin.Defaults()
	throttled := newThrottle()

	assert.Zero(t, throttled.wait("a", start, &limits), "a username that never failed may try")

	for range limits.Failures - 1 {
		throttled.fail("a", start)
	}

	assert.Zero(t, throttled.wait("a", start, &limits))

	throttled.fail("a", start)
	throttled.fail("a", start)
	assert.Equal(t, time.Minute, throttled.wait("a", start, &limits))
	assert.Equal(t, 30*time.Second, throttled.wait("a", start.Add(30*time.Second), &limits), "the wait runs down")

	throttled.fail("a", start.Add(forgetAfter))
	assert.Zero(t, throttled.wait("a", start.Add(forgetAfter), &limits), "a day later, the count starts over")
}

// TestThrottleMakeRoom covers a full throttle. Forgotten usernames go first.
// When none are forgotten, the one whose latest failure is oldest goes.
func TestThrottleMakeRoom(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, time.October, 22, 12, 0, 0, 0, time.UTC)
	limits := newThrottle()

	for i := range maxTracked {
		limits.fail(strconv.Itoa(i), start.Add(time.Duration(i)*time.Second))
	}

	limits.fail("new", start.Add(time.Hour))
	assert.Len(t, limits.failures, maxTracked)
	assert.NotContains(t, limits.failures, "0", "the oldest went")
	assert.Contains(t, limits.failures, "new")

	limits.fail("later", start.Add(2*forgetAfter))
	assert.Len(t, limits.failures, 1, "every forgotten username went")
}
