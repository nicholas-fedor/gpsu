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

	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// recorded starts a notifier that records its history. It runs the notifier
// while queue fills its targets. It then stops the notifier so every outcome
// is saved.
//
// Parameters:
//   - t: the test.
//   - minimum: the target's minimum severity.
//   - queue: queues events before the notifier runs.
//
// Returns:
//   - []Record: the history from newest to oldest.
//   - *fakeGotify: the target.
func recorded(t *testing.T, minimum Severity, setup func(*fakeGotify), queue func(*Notifier)) []Record {
	t.Helper()

	fake, target := startGotify(t)
	target.MinSeverity = minimum
	setup(fake)

	memory := &memoryStore{rows: nil, audits: nil, history: nil, settings: nil, mu: sync.Mutex{}}
	log := &warnings{messages: nil, mu: sync.Mutex{}}

	notifier, err := New([]Target{target}, testPolicy, log, memory)
	require.NoError(t, err)

	notifier.retryAfter = time.Millisecond

	queue(notifier)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	notifier.Run(ctx)

	stored, err := memory.NotificationHistory(t.Context(), time.Time{}, 100)
	require.NoError(t, err)

	records := make([]Record, 0, len(stored))

	for i := range stored {
		record, err := recordOf(&stored[i])
		require.NoError(t, err)

		records = append(records, record)
	}

	return records
}

// outcomes counts the outcomes in a history.
//
// Parameters:
//   - records: the history.
//
// Returns:
//   - map[Outcome]int: the count of each outcome.
func outcomes(records []Record) map[Outcome]int {
	counts := map[Outcome]int{}

	for _, record := range records {
		for _, delivery := range record.Deliveries {
			counts[delivery.Outcome]++
		}
	}

	return counts
}

// TestHistoryOutcomes covers what the history records at a target. A burst
// is sent. The rate limit holds back what follows. A full queue drops the
// rest. Nothing stays pending once the notifier stops.
func TestHistoryOutcomes(t *testing.T) {
	t.Parallel()

	records := recorded(t, SeverityInfo, func(*fakeGotify) {}, func(notifier *Notifier) {
		for range queueLength + 2 {
			notifier.Notify(Event{Time: time.Unix(1, 0), Title: "t", Message: "m", Severity: SeverityWarning})
		}
	})

	require.Len(t, records, queueLength+2)
	assert.Equal(t, map[Outcome]int{
		OutcomeSent: burst, OutcomeHeld: queueLength - burst, OutcomeDropped: 2,
	}, outcomes(records))
	assert.Equal(t, "phone", records[0].Deliveries[0].Target)
	assert.Equal(t, SeverityWarning, records[0].Severity)
}

// TestHistoryFailed covers a target that refuses. The failure and its reason
// are recorded.
func TestHistoryFailed(t *testing.T) {
	t.Parallel()

	records := recorded(t, SeverityInfo, func(fake *fakeGotify) { fake.status = http.StatusUnauthorized },
		func(notifier *Notifier) { notifier.Notify(Event{Title: "t", Message: "m", Severity: SeverityInfo}) })

	require.Len(t, records, 1)
	require.Len(t, records[0].Deliveries, 1)
	assert.Equal(t, OutcomeFailed, records[0].Deliveries[0].Outcome)
	assert.NotEmpty(t, records[0].Deliveries[0].Reason)
	assert.NotContains(t, records[0].Deliveries[0].Reason, gotifyToken)
}

// TestHistoryBelowMinimum covers an event no target takes. It is still
// recorded with no deliveries.
func TestHistoryBelowMinimum(t *testing.T) {
	t.Parallel()

	records := recorded(t, SeverityCritical, func(*fakeGotify) {},
		func(notifier *Notifier) { notifier.Notify(Event{Title: "t", Message: "m", Severity: SeverityInfo}) })

	require.Len(t, records, 1)
	assert.Empty(t, records[0].Deliveries)
}

// TestHistoryTest covers a test sent from the web UI. It is recorded with
// its one target through the manager's history.
func TestHistoryTest(t *testing.T) {
	t.Parallel()

	fix := newManaged(t, seal.NewKeyring(testKey(t, "k")))
	notifier := fix.manager.cfg.Notifier
	notifier.history = newHistorian(fix.store, notifier.log)

	view, err := fix.manager.Create(t.Context(), "sam",
		&Draft{URL: fix.url, Name: "phone", MinSeverity: SeverityInfo, Enabled: true})
	require.NoError(t, err)
	_, err = fix.manager.Test(t.Context(), "sam", view.ID, &Draft{})
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	notifier.Run(ctx)

	records, err := fix.manager.History(t.Context(), time.Time{}, 10)
	require.NoError(t, err)
	require.Len(t, records, 1)
	assert.Equal(t, "gpsu test notification", records[0].Title)
	assert.Equal(t, []Delivery{{Target: "phone", Outcome: OutcomeSent, Reason: ""}}, records[0].Deliveries)
}

// TestHistorianBounds covers the writer's limits. An outcome for a record it
// does not hold is ignored. It holds at most so many open records.
func TestHistorianBounds(t *testing.T) {
	t.Parallel()

	memory := &memoryStore{rows: nil, audits: nil, history: nil, settings: nil, mu: sync.Mutex{}}
	writer := newHistorian(memory, &warnings{messages: nil, mu: sync.Mutex{}})

	writer.apply(t.Context(), update{record: nil, id: "missing", delivery: Delivery{Target: "x", Outcome: OutcomeSent}})
	assert.Empty(t, memory.history)

	for range openRecords + 10 {
		record := Record{ID: time.Now().String() + string(rune(len(memory.history))), Deliveries: []Delivery{{
			Target: "phone", Outcome: OutcomePending, Reason: "",
		}}}
		writer.apply(t.Context(), update{record: &record, id: record.ID, delivery: Delivery{}})
	}

	assert.LessOrEqual(t, len(writer.open), openRecords)
	assert.Len(t, writer.order, len(writer.open))
	assert.Nil(t, newHistorian(nil, nil), "no history, no writer")

	var empty *historian

	empty.add(&Record{})
	empty.outcome("x", Delivery{})

	_, err := recordOf(&store.NotificationRecord{Deliveries: "not json"})
	require.Error(t, err)
}
