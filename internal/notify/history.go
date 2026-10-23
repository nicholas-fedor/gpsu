// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/store"
)

// History keeps the notifications gpsu sent.
type History interface {
	// SaveNotification records a notification or replaces its record.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - record: the notification.
	//
	// Returns:
	//   - error: a failed statement.
	SaveNotification(ctx context.Context, record *store.NotificationRecord) error
}

// Outcome is what became of a notification at one target.
type Outcome string

// Delivery is what became of a notification at one target. It never holds
// the target's URL.
type Delivery struct {
	// Target is the target's name.
	Target string `json:"target"`

	// Outcome is what became of it.
	Outcome Outcome `json:"outcome"`

	// Reason says why it failed, or is "".
	Reason string `json:"reason,omitempty"`
}

// Record is one notification and what became of it at each target.
type Record struct {
	// Time is when it happened.
	Time time.Time

	// ID identifies it.
	ID string

	// Server is the server it concerns, or "" for gpsu itself.
	Server string

	// Title is its summary.
	Title string

	// Deliveries are each target's outcome.
	Deliveries []Delivery

	// Severity is how urgent it was.
	Severity Severity
}

// historian saves each notification and its outcomes. It works off the path
// of the control tick.
type historian struct {
	// history keeps the records.
	history History

	// log records records that could not be saved.
	log Logger

	// updates carry new records and outcomes to the writer.
	updates chan update

	// open holds the records with a delivery still pending. It is keyed by ID.
	open map[string]*Record

	// order lists the open records' IDs from oldest to newest.
	order []string
}

// update is a new record or one target's outcome for a record.
type update struct {
	// record is a new record, or nil for an outcome.
	record *Record

	// id is the record an outcome belongs to.
	id string

	// delivery is the outcome.
	delivery Delivery
}

// Outcomes.
const (
	// OutcomePending is a notification queued for a target.
	OutcomePending Outcome = "pending"

	// OutcomeSent is a notification the target accepted.
	OutcomeSent Outcome = "sent"

	// OutcomeFailed is a notification the target refused or did not answer.
	OutcomeFailed Outcome = "failed"

	// OutcomeHeld is a notification the rate limit held back.
	OutcomeHeld Outcome = "held"

	// OutcomeDropped is a notification dropped because the target's queue
	// was full.
	OutcomeDropped Outcome = "dropped"
)

// History limits.
const (
	// historyQueue is how many updates wait for the writer.
	historyQueue = 256

	// openRecords is how many records with pending deliveries are kept in
	// memory.
	openRecords = 256

	// saveTimeout bounds saving one record.
	saveTimeout = 5 * time.Second
)

// newHistorian returns a writer for history. It returns nil when history is
// nil.
//
// Parameters:
//   - history: keeps the records, or nil.
//   - log: records records that could not be saved.
//
// Returns:
//   - *historian: the writer, or nil.
func newHistorian(history History, log Logger) *historian {
	if history == nil {
		return nil
	}

	return &historian{
		history: history, log: log, updates: make(chan update, historyQueue), open: map[string]*Record{}, order: nil,
	}
}

// add queues a new record without waiting. It does nothing without history.
//
// Parameters:
//   - record: the record.
func (h *historian) add(record *Record) {
	if h == nil {
		return
	}

	select {
	case h.updates <- update{record: record, id: record.ID, delivery: Delivery{}}:
	default:
	}
}

// apply merges one update and saves the record it touches.
//
// Parameters:
//   - ctx: the notifier's context. Its values are kept.
//   - next: the update.
func (h *historian) apply(ctx context.Context, next update) {
	record := next.record

	if record == nil {
		record = h.open[next.id]
		if record == nil {
			return
		}

		for i := range record.Deliveries {
			if record.Deliveries[i].Target == next.delivery.Target {
				record.Deliveries[i] = next.delivery
			}
		}
	} else {
		h.open[record.ID] = record
		h.order = append(h.order, record.ID)
	}

	h.save(ctx, record)

	if !pending(record) {
		delete(h.open, record.ID)
	}

	for len(h.order) > openRecords || (len(h.order) > 0 && h.open[h.order[0]] == nil) {
		delete(h.open, h.order[0])

		h.order = h.order[1:]
	}
}

// outcome queues one target's outcome without waiting. It does nothing
// without history.
//
// Parameters:
//   - id: the record.
//   - delivery: the outcome.
func (h *historian) outcome(id string, delivery Delivery) {
	if h == nil || id == "" {
		return
	}

	select {
	case h.updates <- update{record: nil, id: id, delivery: delivery}:
	default:
	}
}

// run saves updates until ctx ends. It then saves those still queued.
//
// Parameters:
//   - ctx: ends the writer.
func (h *historian) run(ctx context.Context) {
	for {
		select {
		case next := <-h.updates:
			h.apply(ctx, next)
		case <-ctx.Done():
			for {
				select {
				case next := <-h.updates:
					h.apply(ctx, next)
				default:
					return
				}
			}
		}
	}
}

// save writes a record and logs a failure.
//
// Parameters:
//   - ctx: the notifier's context. Its values are kept.
//   - record: the record.
func (h *historian) save(ctx context.Context, record *Record) {
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()

	deliveries, _ := json.Marshal(record.Deliveries)

	err := h.history.SaveNotification(saveCtx, &store.NotificationRecord{
		Time: record.Time, ID: record.ID, Server: record.Server, Title: record.Title,
		Deliveries: string(deliveries), Severity: int(record.Severity),
	})
	if err != nil {
		h.log.Warn(ctx, "Recording a notification failed", keyError, err)
	}
}

// pending reports whether a record still waits on a target.
//
// Parameters:
//   - record: the record.
//
// Returns:
//   - bool: true while a delivery is pending.
func pending(record *Record) bool {
	for _, delivery := range record.Deliveries {
		if delivery.Outcome == OutcomePending {
			return true
		}
	}

	return false
}

// recordOf reads a stored record.
//
// Parameters:
//   - stored: the stored record.
//
// Returns:
//   - Record: the record.
//   - error: deliveries that do not decode.
func recordOf(stored *store.NotificationRecord) (Record, error) {
	var deliveries []Delivery

	err := json.Unmarshal([]byte(stored.Deliveries), &deliveries)
	if err != nil {
		return Record{}, fmt.Errorf("notify: read deliveries of %s: %w", stored.ID, err)
	}

	return Record{
		Time: stored.Time, ID: stored.ID, Server: stored.Server, Title: stored.Title, Deliveries: deliveries,
		Severity: Severity(stored.Severity),
	}, nil
}
