// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package accounts

import (
	"maps"
	"slices"
	"sync"
	"time"
)

// throttle makes usernames that keep failing wait longer before each
// attempt. It keeps every username tried. Unknown ones count too.
type throttle struct {
	// failures are each username's recent failures.
	failures map[string]*failures

	// mu guards failures.
	mu sync.Mutex
}

// failures are one username's recent failures.
type failures struct {
	// last is when the latest happened.
	last time.Time

	// count is how many happened in a row.
	count int
}

// Throttle settings.
const (
	// freeFailures are how many failures in a row a username may make before
	// it waits.
	freeFailures = 5

	// firstWait is the wait after the free failures. It doubles with each
	// failure after that.
	firstWait = 30 * time.Second

	// maxWait is the longest wait.
	maxWait = 15 * time.Minute

	// forgetAfter forgets a username's failures this long after its latest.
	forgetAfter = 24 * time.Hour

	// maxTracked is how many usernames are kept. The one whose latest
	// failure is oldest goes first.
	maxTracked = 4096
)

// newThrottle returns a throttle with no failures.
//
// Returns:
//   - *throttle: the throttle.
func newThrottle() *throttle {
	return &throttle{failures: map[string]*failures{}, mu: sync.Mutex{}}
}

// fail records a failure.
//
// Parameters:
//   - name: the username.
//   - now: the time.
func (t *throttle) fail(name string, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()

	entry := t.failures[name]
	if entry == nil || now.Sub(entry.last) >= forgetAfter {
		t.makeRoom(now)

		entry = &failures{last: now, count: 0}
		t.failures[name] = entry
	}

	entry.count++

	entry.last = now
}

// forget clears a username's failures after it signs in.
//
// Parameters:
//   - name: the username.
func (t *throttle) forget(name string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	delete(t.failures, name)
}

// makeRoom drops forgotten usernames. It then drops the oldest while the
// throttle is full. The caller holds mu.
//
// Parameters:
//   - now: the time.
func (t *throttle) makeRoom(now time.Time) {
	if len(t.failures) < maxTracked {
		return
	}

	maps.DeleteFunc(t.failures, func(_ string, entry *failures) bool {
		return now.Sub(entry.last) >= forgetAfter
	})

	if len(t.failures) < maxTracked {
		return
	}

	names := slices.Collect(maps.Keys(t.failures))
	oldest := slices.MinFunc(names, func(a, b string) int {
		return t.failures[a].last.Compare(t.failures[b].last)
	})

	delete(t.failures, oldest)
}

// wait returns how long a username must wait before its next attempt.
//
// Parameters:
//   - name: the username.
//   - now: the time.
//
// Returns:
//   - [time.Duration]: the wait, or 0 when it may try now.
func (t *throttle) wait(name string, now time.Time) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()

	entry := t.failures[name]
	if entry == nil || entry.count < freeFailures {
		return 0
	}

	wait := firstWait << min(entry.count-freeFailures, 5) //nolint:mnd // 30s doubled 5 times passes maxWait.

	return max(entry.last.Add(min(wait, maxWait)).Sub(now), 0)
}
