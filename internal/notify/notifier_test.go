// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Retry schedules for tests. A test then never waits on the real schedule.
var (
	// quickRetry tries a failed send again within a few milliseconds. It
	// keeps trying for 10 s, so a target that recovers is reached even on a
	// busy machine.
	quickRetry = backoff{first: time.Millisecond, longest: 4 * time.Millisecond, within: 10 * time.Second}

	// shortRetry tries a failed send again for 20 ms. A target that stays
	// down then gives up quickly.
	shortRetry = backoff{first: time.Millisecond, longest: 4 * time.Millisecond, within: 20 * time.Millisecond}
)

// warnings keeps the warnings a notifier logs.
type warnings struct {
	// messages holds the warnings from oldest to newest.
	messages []string

	// mu guards messages.
	mu sync.Mutex
}

// Warn keeps a warning.
//
// Parameters:
//   - ctx: unused.
//   - msg: the message.
//   - args: unused.
func (w *warnings) Warn(_ context.Context, msg string, _ ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.messages = append(w.messages, msg)
}

// newNotifier returns a notifier with one target. The target is a fake
// Gotify.
//
// Parameters:
//   - t: the test.
//   - minimum: the target's minimum severity.
//
// Returns:
//   - *Notifier: the notifier.
//   - *fakeGotify: the target.
//   - *warnings: the notifier's warnings.
func newNotifier(t *testing.T, minimum Severity) (*Notifier, *fakeGotify, *warnings) {
	t.Helper()

	fake, target := startGotify(t)
	target.MinSeverity = minimum
	log := &warnings{messages: nil, mu: sync.Mutex{}}

	notifier, err := New([]Target{target}, testPolicy, log, nil)
	require.NoError(t, err)

	return notifier, fake, log
}

// TestNotifyFilters covers a target's minimum severity. Less urgent events
// never reach its queue.
func TestNotifyFilters(t *testing.T) {
	t.Parallel()

	notifier, _, _ := newNotifier(t, SeverityWarning)

	notifier.Notify(Event{Title: "info", Severity: SeverityInfo})
	notifier.Notify(Event{Title: "warning", Severity: SeverityWarning})
	notifier.Notify(Event{Title: "critical", Severity: SeverityCritical})

	assert.Len(t, notifier.workers["phone"].queue, 2)
}

// TestNotifyDrops covers a full queue. The event is dropped and counted.
// Notify never blocks.
func TestNotifyDrops(t *testing.T) {
	t.Parallel()

	notifier, _, _ := newNotifier(t, SeverityInfo)

	for range queueLength + 2 {
		notifier.Notify(Event{Title: "t", Severity: SeverityInfo})
	}

	assert.Equal(t, int64(2), notifier.Dropped())
}

// TestRun covers delivery. An event queued while the notifier runs is sent.
// One queued as it stops is still sent before Run returns.
func TestRun(t *testing.T) {
	t.Parallel()

	notifier, fake, _ := newNotifier(t, SeverityInfo)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		notifier.Run(ctx)
		close(done)
	}()

	notifier.Notify(Event{Title: "first", Message: "m", Severity: SeverityInfo})
	require.Eventually(t, func() bool { return len(fake.received()) == 1 }, 5*time.Second, time.Millisecond)

	notifier.Notify(Event{Title: "last", Message: "m", Severity: SeverityInfo})
	cancel()
	<-done

	messages := fake.received()
	require.Len(t, messages, 2)
	assert.Equal(t, "last", messages[1].Title)
}

// TestDeliverRateLimit covers the rate limit. A burst passes. The next
// event is held back. The next one sent says how many were.
func TestDeliverRateLimit(t *testing.T) {
	t.Parallel()

	notifier, fake, _ := newNotifier(t, SeverityInfo)
	target := notifier.workers["phone"]

	for range burst + 1 {
		notifier.deliver(t.Context(), t.Context(), target, &Event{Title: "t", Message: "m", Severity: SeverityInfo})
	}

	assert.Len(t, fake.received(), burst)
	assert.Equal(t, 1, target.held)

	target.last = target.last.Add(-refill)

	notifier.deliver(t.Context(), t.Context(), target, &Event{Title: "t", Message: "m", Severity: SeverityInfo})

	messages := fake.received()
	require.Len(t, messages, burst+1)
	assert.Contains(t, messages[burst].Message, "held back earlier notifications: 1")
	assert.Zero(t, target.held)
}

// TestTake covers the rate limit's bucket. It holds a burst. It refills one
// send for each refill period. It never holds more than a burst.
func TestTake(t *testing.T) {
	t.Parallel()

	start := time.Unix(1000, 0)
	bucket := &worker{last: time.Time{}, sender: nil, queue: nil, tokens: burst, held: 0}

	for range burst {
		assert.True(t, bucket.take(start))
	}

	assert.False(t, bucket.take(start))
	assert.True(t, bucket.take(start.Add(refill)))
	assert.False(t, bucket.take(start.Add(refill)))

	for range burst {
		assert.True(t, bucket.take(start.Add(100*refill)))
	}

	assert.False(t, bucket.take(start.Add(100*refill)))
}

// TestDeliverRetries covers a send that fails while a target is down. It is
// tried again until it is sent. Only the first failure is logged.
func TestDeliverRetries(t *testing.T) {
	t.Parallel()

	notifier, fake, log := newNotifier(t, SeverityInfo)
	notifier.retry = quickRetry

	fake.mu.Lock()
	fake.failing = 3
	fake.mu.Unlock()

	notifier.deliver(t.Context(), t.Context(), notifier.workers["phone"],
		&Event{Time: time.Now(), Title: "t", Message: "m", Severity: SeverityInfo})

	messages := fake.received()
	require.Len(t, messages, 1)
	assert.Equal(t, "m", messages[0].Message, "an event sent within a minute needs no note")
	assert.Equal(t, []string{"Sending a notification failed"}, log.messages)
}

// TestDeliverGivesUp covers a target that stays down. The send is tried
// again until the retries run out. Then the failure is logged.
func TestDeliverGivesUp(t *testing.T) {
	t.Parallel()

	notifier, fake, log := newNotifier(t, SeverityInfo)
	notifier.retry = shortRetry

	fake.mu.Lock()
	fake.status = http.StatusServiceUnavailable
	fake.mu.Unlock()

	started := time.Now()

	notifier.deliver(t.Context(), t.Context(), notifier.workers["phone"],
		&Event{Time: time.Now(), Title: "t", Message: "m", Severity: SeverityInfo})

	assert.Less(t, time.Since(started), time.Second)
	assert.Equal(t, []string{"Sending a notification failed", "A notification was not sent"}, log.messages)
}

// TestDeliverLate covers an event sent a minute or more after it happened.
// Its message says how long ago that was.
func TestDeliverLate(t *testing.T) {
	t.Parallel()

	notifier, fake, _ := newNotifier(t, SeverityInfo)
	notifier.retry = quickRetry

	fake.mu.Lock()
	fake.failing = 1
	fake.mu.Unlock()

	notifier.deliver(t.Context(), t.Context(), notifier.workers["phone"],
		&Event{Time: time.Now().Add(-3 * time.Minute), Title: "t", Message: "m", Severity: SeverityCritical})

	messages := fake.received()
	require.Len(t, messages, 1)
	assert.Regexp(t, `^m\n\nThis happened 3m [0-9]+s ago\. gpsu could not send it sooner\.$`, messages[0].Message)
}

// TestDeliverStops covers a worker that stops while a send waits to be tried
// again. The wait ends at once and the failure is logged.
func TestDeliverStops(t *testing.T) {
	t.Parallel()

	notifier, fake, log := newNotifier(t, SeverityInfo)
	notifier.retry = backoff{first: time.Hour, longest: time.Hour, within: 2 * time.Hour}

	fake.mu.Lock()
	fake.status = http.StatusServiceUnavailable
	fake.mu.Unlock()

	stopping, stop := context.WithCancel(t.Context())
	time.AfterFunc(10*time.Millisecond, stop)

	notifier.deliver(stopping, t.Context(), notifier.workers["phone"],
		&Event{Time: time.Now(), Title: "t", Message: "m", Severity: SeverityInfo})

	assert.Equal(t, []string{"Sending a notification failed", "A notification was not sent"}, log.messages)
}

// TestRunKeepsOrder covers events queued behind one whose send fails. They
// wait for it. The target receives every event in the order it happened.
func TestRunKeepsOrder(t *testing.T) {
	t.Parallel()

	notifier, fake, _ := newNotifier(t, SeverityInfo)
	notifier.retry = quickRetry

	fake.mu.Lock()
	fake.failing = 2
	fake.mu.Unlock()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		notifier.Run(ctx)
		close(done)
	}()

	for _, title := range []string{"stopped", "cannot be read", "runs again"} {
		notifier.Notify(Event{Time: time.Now(), Title: title, Message: "m", Severity: SeverityInfo})
	}

	require.Eventually(t, func() bool { return len(fake.received()) == 3 }, 5*time.Second, time.Millisecond)
	cancel()
	<-done

	titles := make([]string, 0, 3)
	for _, message := range fake.received() {
		titles = append(titles, message.Title)
	}

	assert.Equal(t, []string{"stopped", "cannot be read", "runs again"}, titles)
}

// TestNewRejects covers a target that cannot be used.
func TestNewRejects(t *testing.T) {
	t.Parallel()

	_, err := New([]Target{{URL: "nosuch://x", Name: "x", MinSeverity: SeverityInfo}}, testPolicy, &warnings{}, nil)
	require.ErrorIs(t, err, ErrTarget)
}

// TestSet covers changing targets while the notifier runs. An unchanged
// target keeps its worker. A new policy starts a new worker for each target.
// A new target starts sending at once. A removed target receives nothing
// more. A target that cannot be used leaves the targets as they were.
func TestSet(t *testing.T) {
	t.Parallel()

	notifier, phone, _ := newNotifier(t, SeverityInfo)
	team, teamTarget := startGotify(t)
	teamTarget.Name = "team"

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		notifier.Run(ctx)
		close(done)
	}()

	t.Cleanup(func() {
		cancel()
		<-done
	})

	kept := notifier.workers["phone"]
	phoneTarget := kept.sender.target

	require.NoError(t, notifier.Set([]Target{phoneTarget, teamTarget}, testPolicy))
	assert.Same(t, kept, notifier.workers["phone"], "an unchanged target keeps its worker")

	notifier.Notify(Event{Title: "both", Message: "m", Severity: SeverityInfo})
	require.Eventually(t, func() bool { return len(phone.received()) == 1 && len(team.received()) == 1 },
		5*time.Second, time.Millisecond)

	private := testPolicy
	private.AllowPrivate = !testPolicy.AllowPrivate

	require.NoError(t, notifier.Set([]Target{phoneTarget, teamTarget}, private))
	assert.NotSame(t, kept, notifier.workers["phone"], "a new policy gives each target a new worker")

	require.NoError(t, notifier.Set([]Target{teamTarget}, testPolicy))

	notifier.Notify(Event{Title: "team only", Message: "m", Severity: SeverityInfo})
	require.Eventually(t, func() bool { return len(team.received()) == 2 }, 5*time.Second, time.Millisecond)
	assert.Len(t, phone.received(), 1, "a removed target receives nothing more")

	err := notifier.Set([]Target{{URL: "nosuch://x", Name: "bad", MinSeverity: SeverityInfo}}, testPolicy)
	require.ErrorIs(t, err, ErrTarget)
	assert.Contains(t, notifier.workers, "team", "a failed Set changes nothing")
}

// TestSend covers sending to a target at once outside its queue. A test from
// the web UI sends this way.
func TestSend(t *testing.T) {
	t.Parallel()

	notifier, _, _ := newNotifier(t, SeverityInfo)
	other, target := startGotify(t)

	require.NoError(t, notifier.Send(t.Context(), target, &Event{Title: "Test", Message: "m", Severity: SeverityInfo}))
	assert.Len(t, other.received(), 1)

	err := notifier.Send(t.Context(), Target{URL: "nosuch://x", Name: "x", MinSeverity: SeverityInfo}, &Event{})
	require.ErrorIs(t, err, ErrTarget)
}
