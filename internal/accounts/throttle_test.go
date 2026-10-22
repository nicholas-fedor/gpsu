// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package accounts

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// TestThrottleWait covers the wait's growth. It doubles from 30 seconds and
// stops at 15 minutes. Failures are forgotten a day after the latest.
func TestThrottleWait(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, time.October, 22, 12, 0, 0, 0, time.UTC)
	limits := newThrottle()

	for range freeFailures - 1 {
		limits.fail("a", start)
	}

	assert.Zero(t, limits.wait("a", start))

	want := []time.Duration{
		30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, maxWait, maxWait,
	}
	for _, wait := range want {
		limits.fail("a", start)
		assert.Equal(t, wait, limits.wait("a", start))
	}

	assert.Equal(t, maxWait-time.Minute, limits.wait("a", start.Add(time.Minute)), "the wait runs down")

	limits.fail("a", start.Add(forgetAfter))
	assert.Zero(t, limits.wait("a", start.Add(forgetAfter)), "a day later, the count starts over")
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
